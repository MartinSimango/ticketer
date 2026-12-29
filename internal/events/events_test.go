//go:build unit

// The tests run against a real database inside synctest bubbles: time is
// virtual, so hours of retries take no time, synctest.Wait says when the
// dispatcher is idle, and a goroutine left behind fails the test.
package events_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// month is a retention that no test outlasts. The tests that sleep keep it to
// some hours, because every poll in them is real work.
const month = 30 * 24 * time.Hour

// consumer records what it gets. handle, if set, decides the results.
type consumer struct {
	name   string
	handle func(ctx context.Context, e api.Event) error

	mu  sync.Mutex
	ids []string
	at  []time.Time
}

func (c *consumer) Name() string { return c.name }

func (c *consumer) Handle(ctx context.Context, e api.Event) error {
	c.mu.Lock()
	c.ids = append(c.ids, e.Id)
	c.at = append(c.at, time.Now())
	c.mu.Unlock()
	if c.handle == nil {
		return nil
	}
	return c.handle(ctx, e)
}

// got returns the ids handled so far, repeats included.
func (c *consumer) got() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.ids)
}

type fixture struct {
	*testing.T
	store    *storage.Store
	projects *service.ProjectService
	tickets  *service.TicketService
}

// open opens the database at path. Close it before the bubble ends.
func open(t *testing.T, path string) fixture {
	t.Helper()
	s, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	s.OneConnection()
	return fixture{t, s, service.NewProjectService(s), service.NewTicketService(s)}
}

// bubble runs a test in a bubble with a database that has project WEB, whose
// creation is event 1.
func bubble(t *testing.T, test func(t *testing.T, f fixture)) {
	synctest.Test(t, func(t *testing.T) {
		f := open(t, filepath.Join(t.TempDir(), "ticketer.db"))
		defer f.store.Close()
		_, err := f.projects.Create(t.Context(), api.ProjectCreate{Key: "WEB", Name: "Web"})
		require.NoError(t, err)
		test(t, f)
	})
}

// add creates n tickets, which makes n events.
func (f fixture) add(n int) {
	f.Helper()
	for range n {
		_, err := f.tickets.Create(f.Context(), api.TicketCreate{Project: "WEB", Title: "x"})
		require.NoError(f, err)
	}
}

func (f fixture) start(retention time.Duration, consumers ...events.Consumer) *events.Dispatcher {
	f.Helper()
	d := events.NewDispatcher(f.store, retention, consumers...)
	require.NoError(f, d.Start(f.Context()))
	return d
}

func ids(from, to int) []string {
	out := []string{}
	for i := from; i <= to; i++ {
		out = append(out, strconv.Itoa(i))
	}
	return out
}

func TestDispatcher_DeliversAtOnceAndInOrder(t *testing.T) {
	bubble(t, func(t *testing.T, f fixture) {
		a, b := &consumer{name: "a"}, &consumer{name: "b"}
		defer f.start(month, a, b).Stop()
		began := time.Now()
		f.add(5)
		synctest.Wait()
		assert.Equal(t, ids(2, 6), a.got(), "a new consumer starts from now, without event 1")
		assert.Equal(t, ids(2, 6), b.got())
		assert.Less(t, time.Since(began), time.Second, "without waiting for a poll")
	})
}

func TestDispatcher_PicksUpWhereItLeftOff(t *testing.T) {
	bubble(t, func(t *testing.T, f fixture) {
		a := &consumer{name: "a"}
		d := f.start(month, a)
		f.add(1)
		synctest.Wait()
		d.Stop()
		f.add(2) // while it is down

		b := &consumer{name: "b"}
		defer f.start(month, a, b).Stop()
		synctest.Wait()
		assert.Equal(t, ids(2, 4), a.got())
		assert.Empty(t, b.got(), "a consumer added later gets no history")
	})
}

func TestDispatcher_StoppedDuringDelivery(t *testing.T) {
	bubble(t, func(t *testing.T, f fixture) {
		a := &consumer{name: "a", handle: func(ctx context.Context, _ api.Event) error {
			<-ctx.Done()
			return ctx.Err()
		}}
		d := f.start(month, a)
		f.add(1)
		synctest.Wait()
		began := time.Now()
		d.Stop()
		assert.Less(t, time.Since(began), time.Second)

		a.handle = nil
		defer f.start(month, a).Stop()
		synctest.Wait()
		assert.Equal(t, []string{"2", "2"}, a.got(), "delivered again, at once")
	})
}

func TestDispatcher_StopDoesNotWaitForever(t *testing.T) {
	bubble(t, func(t *testing.T, f fixture) {
		a := &consumer{name: "a", handle: func(context.Context, api.Event) error {
			time.Sleep(time.Minute) // ignores ctx
			return nil
		}}
		d := f.start(month, a)
		f.add(1)
		synctest.Wait()
		began := time.Now()
		d.Stop()
		assert.Equal(t, 5*time.Second, time.Since(began))
		time.Sleep(time.Minute) // let the consumer end before the bubble does
	})
}

func TestDispatcher_SlowAndFailingConsumersHoldUpNobody(t *testing.T) {
	bubble(t, func(t *testing.T, f fixture) {
		good := &consumer{name: "good"}
		slow := &consumer{name: "slow", handle: func(ctx context.Context, _ api.Event) error {
			select {
			case <-time.After(time.Hour):
			case <-ctx.Done():
			}
			return ctx.Err()
		}}
		failing := &consumer{name: "failing", handle: func(context.Context, api.Event) error { return errors.New("down") }}
		panicking := &consumer{name: "panicking", handle: func(context.Context, api.Event) error { panic("oops") }}
		defer f.start(month, slow, failing, panicking, good).Stop()

		f.add(1)
		synctest.Wait()
		began := time.Now()
		for i := range 50 {
			to := []string{"done", "todo"}[i%2]
			_, err := f.tickets.Move(t.Context(), "WEB-001", api.TicketMove{Status: to})
			require.NoError(t, err)
		}
		synctest.Wait()
		assert.Less(t, time.Since(began), time.Minute, "moves wait for no consumer")
		assert.Equal(t, ids(2, 52), good.got())
		assert.Equal(t, []string{"2"}, slow.got())
		for _, c := range []*consumer{failing, panicking} {
			assert.Subset(t, c.got(), ids(2, 52), "%s: failed events don't block the next ones", c.name)
		}
	})
}

func TestDispatcher_Retries(t *testing.T) {
	t.Run("until it works, across restarts", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			fail := true
			a := &consumer{name: "a", handle: func(_ context.Context, e api.Event) error {
				if e.Id == "2" && fail {
					return errors.New("down")
				}
				return nil
			}}
			d := f.start(month, a)
			f.add(2)
			synctest.Wait()
			assert.Equal(t, []string{"2", "3"}, a.got())
			time.Sleep(time.Second)
			synctest.Wait()
			assert.Equal(t, []string{"2", "3", "2"}, a.got())
			d.Stop()

			fail = false
			defer f.start(month, a).Stop()
			time.Sleep(5 * time.Hour)
			synctest.Wait()
			assert.Equal(t, []string{"2", "3", "2", "2"}, a.got())
		})
	})

	t.Run("with longer and longer waits, until the limit", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			a := &consumer{name: "a", handle: func(context.Context, api.Event) error { return errors.New("down") }}
			defer f.start(month, a).Stop()
			f.add(1)
			time.Sleep(5 * time.Hour)
			synctest.Wait()
			require.Len(t, a.at, 10)
			for i, longest := range []time.Duration{
				time.Second, 4 * time.Second, 16 * time.Second, 64 * time.Second, 256 * time.Second, 1024 * time.Second,
				time.Hour, time.Hour, time.Hour,
			} {
				wait := a.at[i+1].Sub(a.at[i])
				assert.LessOrEqual(t, wait, longest, "wait %d", i+1)
				assert.GreaterOrEqual(t, wait, longest/2-time.Millisecond, "wait %d", i+1)
			}
		})
	})

	t.Run("not after a permanent failure", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			a := &consumer{name: "a", handle: func(context.Context, api.Event) error {
				return events.Permanent(errors.New("gone"))
			}}
			defer f.start(month, a).Stop()
			f.add(2)
			time.Sleep(5 * time.Hour)
			synctest.Wait()
			assert.Equal(t, ids(2, 3), a.got())
		})
	})
}

// Another process can write events too, and can't wake the dispatcher.
func TestDispatcher_PollsForEventsOfOtherProcesses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "ticketer.db")
		f, other := open(t, path), open(t, path)
		defer f.store.Close()
		defer other.store.Close()
		a := &consumer{name: "a"}
		d := f.start(month, a)
		defer d.Stop()
		sub := d.Subscribe(1)
		time.Sleep(time.Second) // two connections may wait for each other's locks
		_, err := other.projects.Create(t.Context(), api.ProjectCreate{Key: "WEB", Name: "Web"})
		require.NoError(t, err)
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, ids(1, 1), a.got())
		assert.Len(t, sub.C, 1)
	})
}

func TestDispatcher_Retention(t *testing.T) {
	const retention = 6 * time.Hour
	stored := func(f fixture) []string {
		es, err := service.NewEventService(f.store).List(f.Context(), service.EventFilter{})
		require.NoError(f, err)
		out := []string{}
		for _, e := range es {
			out = append(out, e.Id)
		}
		return out
	}

	t.Run("deletes old events and keeps recent ones", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			d := f.start(retention, &consumer{name: "a"})
			defer d.Stop()
			f.add(1)
			time.Sleep(retention - 2*time.Hour)
			f.add(1)
			synctest.Wait()
			assert.Equal(t, ids(1, 3), stored(f))
			time.Sleep(4 * time.Hour)
			synctest.Wait()
			assert.Equal(t, ids(3, 3), stored(f))
			time.Sleep(retention)
			synctest.Wait()
			assert.Equal(t, ids(3, 3), stored(f), "the newest stays, however old")
			f.add(1)
			time.Sleep(2 * time.Hour)
			synctest.Wait()
			assert.Equal(t, ids(4, 4), stored(f))
		})
	})

	t.Run("keeps what a consumer still needs", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			release := make(chan struct{})
			gone := &consumer{name: "gone"}
			f.start(retention, gone).Stop()
			slow := &consumer{name: "slow", handle: func(_ context.Context, e api.Event) error {
				if e.Id == "3" {
					<-release
				}
				return nil
			}}
			failed := &consumer{name: "failed", handle: func(context.Context, api.Event) error {
				return events.Permanent(errors.New("no"))
			}}
			defer f.start(retention, slow, failed).Stop()
			f.add(3)
			time.Sleep(2 * retention)
			synctest.Wait()
			assert.Equal(t, ids(3, 4), stored(f), "consumers that gave up or no longer exist don't count")
			close(release)
			time.Sleep(time.Hour)
			synctest.Wait()
			assert.Equal(t, ids(4, 4), stored(f))
		})
	})

	t.Run("keeps what is waiting for a retry", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			a := &consumer{name: "a", handle: func(context.Context, api.Event) error { return errors.New("down") }}
			defer f.start(time.Minute, a).Stop()
			f.add(2)
			time.Sleep(time.Hour + time.Minute)
			synctest.Wait()
			assert.Equal(t, ids(2, 3), stored(f))
			time.Sleep(5 * time.Hour)
			synctest.Wait()
			assert.Equal(t, ids(3, 3), stored(f))
		})
	})
}

func received(s *events.Subscription) []string {
	out := []string{}
	for {
		select {
		case e, ok := <-s.C:
			if !ok {
				return append(out, "closed")
			}
			out = append(out, e.Id)
		default:
			return out
		}
	}
}

func TestSubscribe(t *testing.T) {
	bubble(t, func(t *testing.T, f fixture) {
		d := f.start(month)
		f.add(1)
		synctest.Wait()

		quick, slow, left := d.Subscribe(10), d.Subscribe(2), d.Subscribe(10)
		f.add(2)
		synctest.Wait()
		assert.Equal(t, ids(3, 4), received(quick), "events before it subscribed are left out")
		assert.Equal(t, ids(3, 4), received(left))
		left.Close()
		left.Close()
		f.add(1)
		synctest.Wait()
		assert.Equal(t, []string{"closed"}, received(left))
		assert.Equal(t, ids(5, 5), received(quick))
		assert.Equal(t, append(ids(3, 4), "closed"), received(slow), "dropped when its buffer is full")
		slow.Close()

		d.Stop()
		assert.Equal(t, []string{"closed"}, received(quick))
		assert.Equal(t, []string{"closed"}, received(d.Subscribe(1)), "too late")
	})
}

// Whoever commits, everyone sees the events in the order of their ids, and
// none is missing.
func TestOrder_WithConcurrentWriters(t *testing.T) {
	bubble(t, func(t *testing.T, f fixture) {
		a := &consumer{name: "a"}
		d := f.start(month, a)
		defer d.Stop()
		sub := d.Subscribe(200)
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() { f.add(15) })
		}
		wg.Wait()
		synctest.Wait()
		assert.Equal(t, ids(2, 151), a.got())
		assert.Equal(t, ids(2, 151), received(sub))
	})
}

func TestDispatcher_AddAndRemove(t *testing.T) {
	t.Run("while running", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			d := f.start(month)
			defer d.Stop()
			a := &consumer{name: "a"}
			require.NoError(t, d.Add(t.Context(), a))
			f.add(1)
			synctest.Wait()
			assert.Equal(t, ids(2, 2), a.got(), "a new consumer starts from now")
			assert.ErrorContains(t, d.Add(t.Context(), &consumer{name: "a"}), `"a"`, "names are unique")

			d.Remove("a")
			d.Remove("a")
			d.Remove("never added")
			f.add(2)
			synctest.Wait()
			assert.Equal(t, ids(2, 2), a.got())

			require.NoError(t, d.Add(t.Context(), a))
			synctest.Wait()
			assert.Equal(t, ids(2, 4), a.got(), "goes on where it left off")
		})
	})

	t.Run("one the dispatcher started with", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			a, b := &consumer{name: "a"}, &consumer{name: "b"}
			d := f.start(month, a, b)
			defer d.Stop()
			d.Remove("a")
			f.add(1)
			synctest.Wait()
			assert.Empty(t, a.got())
			assert.Equal(t, ids(2, 2), b.got())
		})
	})

	t.Run("removing interrupts the delivery, and waits for it", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			d := f.start(month)
			defer d.Stop()
			ended := false
			a := &consumer{name: "a", handle: func(ctx context.Context, _ api.Event) error {
				<-ctx.Done()
				time.Sleep(time.Second)
				ended = true
				return ctx.Err()
			}}
			require.NoError(t, d.Add(t.Context(), a))
			f.add(1)
			synctest.Wait()
			d.Remove("a")
			assert.True(t, ended)

			a.handle = nil
			require.NoError(t, d.Add(t.Context(), a))
			synctest.Wait()
			assert.Equal(t, []string{"2", "2"}, a.got(), "delivered again, at once")
		})
	})

	t.Run("removing doesn't wait forever", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			d := f.start(month)
			defer d.Stop()
			a := &consumer{name: "a", handle: func(context.Context, api.Event) error {
				time.Sleep(time.Minute) // ignores ctx
				return nil
			}}
			require.NoError(t, d.Add(t.Context(), a))
			f.add(1)
			synctest.Wait()
			began := time.Now()
			d.Remove("a")
			assert.Equal(t, 5*time.Second, time.Since(began))
			time.Sleep(time.Minute) // let the consumer end before the bubble does
		})
	})

	t.Run("before the start and after the stop", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			a, b := &consumer{name: "a"}, &consumer{name: "b"}
			d := events.NewDispatcher(f.store, month, b)
			require.NoError(t, d.Add(t.Context(), a))
			d.Remove("b")
			require.NoError(t, d.Start(t.Context()))
			f.add(1)
			synctest.Wait()
			assert.Equal(t, ids(2, 2), a.got())
			assert.Empty(t, b.got())
			d.Stop()
			d.Remove("a")
			assert.Error(t, d.Add(t.Context(), b))
		})
	})

	t.Run("while events are written", func(t *testing.T) {
		bubble(t, func(t *testing.T, f fixture) {
			d := f.start(month)
			defer d.Stop()
			a := &consumer{name: "a"}
			var wg sync.WaitGroup
			wg.Go(func() { f.add(50) })
			require.NoError(t, d.Add(t.Context(), a))
			for range 20 {
				d.Remove("a")
				require.NoError(t, d.Add(t.Context(), a))
			}
			wg.Wait()
			synctest.Wait()
			got := a.got()
			slices.Sort(got)
			assert.Len(t, slices.Compact(got), len(a.got()), "none twice, since no delivery was interrupted for good")
			assert.Equal(t, "51", a.got()[len(a.got())-1])
		})
	})
}

func TestDispatcher_RetentionWaitsOnlyForLoadedConsumers(t *testing.T) {
	const retention = 6 * time.Hour
	bubble(t, func(t *testing.T, f fixture) {
		d := f.start(retention)
		defer d.Stop()
		stuck := &consumer{name: "stuck", handle: func(ctx context.Context, _ api.Event) error {
			<-ctx.Done()
			return ctx.Err()
		}}
		require.NoError(t, d.Add(t.Context(), stuck))
		f.add(2)
		time.Sleep(2 * retention)
		synctest.Wait()
		n, err := f.store.ListEvents(t.Context(), db.ListEventsParams{Max: 10})
		require.NoError(t, err)
		assert.Len(t, n, 2, "event 2 waits for it")
		d.Remove("stuck")
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		n, err = f.store.ListEvents(t.Context(), db.ListEventsParams{Max: 10})
		require.NoError(t, err)
		require.Len(t, n, 1, "only the newest stays")
		assert.EqualValues(t, 3, n[0].ID)
	})
}

func TestDispatcher_Forget(t *testing.T) {
	bubble(t, func(t *testing.T, f fixture) {
		d := f.start(month)
		defer d.Stop()
		c := &consumer{name: "c", handle: func(context.Context, api.Event) error { return errors.New("no") }}
		require.NoError(t, d.Add(t.Context(), c))
		f.add(1)
		synctest.Wait()
		assert.Error(t, d.Forget(t.Context(), "c"), "it is still there")
		d.Remove("c")
		f.add(1)
		require.NoError(t, d.Forget(t.Context(), "c"))
		require.NoError(t, d.Forget(t.Context(), "never was"))
		require.NoError(t, d.Add(t.Context(), c))
		time.Sleep(time.Hour)
		assert.Equal(t, ids(2, 2), c.got(), "neither the retry nor what it missed")
		f.add(1)
		synctest.Wait()
		assert.Equal(t, append(ids(2, 2), ids(4, 4)...), c.got())
	})
}

func TestLastAttempt(t *testing.T) {
	bubble(t, func(t *testing.T, f fixture) {
		var last []bool
		d := f.start(month, &consumer{name: "c", handle: func(ctx context.Context, _ api.Event) error {
			last = append(last, events.LastAttempt(ctx))
			return errors.New("no")
		}})
		defer d.Stop()
		f.add(1)
		time.Sleep(4 * time.Hour)
		synctest.Wait()
		assert.Equal(t, append(make([]bool, 9), true), last)
	})
}
