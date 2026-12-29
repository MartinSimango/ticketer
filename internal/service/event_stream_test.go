//go:build unit

package service_test

import (
	"context"
	"io"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

type streamFixture struct {
	fixture
	store      *storage.Store
	dispatcher *events.Dispatcher
	streams    *service.EventStreamService
}

// setupStreams returns running streams and project WEB, which is event 1.
func setupStreams(t *testing.T) streamFixture {
	s := testsupport.NewStore(t)
	f := fixtureOn(t, s)
	d := events.NewDispatcher(s, time.Hour)
	require.NoError(t, d.Start(t.Context()))
	t.Cleanup(d.Stop)
	return streamFixture{f, s, d, service.NewEventStreamService(s, d)}
}

func (f streamFixture) add(n int) {
	f.Helper()
	for range n {
		f.ticket("x", "todo")
	}
}

func (f streamFixture) open(after, project string) *service.EventStream {
	f.Helper()
	st, err := f.streams.Open(f.Context(), after, project)
	require.NoError(f, err)
	f.Cleanup(st.Close)
	return st
}

// next returns the ids of the next n events.
func (f streamFixture) next(st *service.EventStream, n int) []string {
	f.Helper()
	ctx, cancel := context.WithTimeout(f.Context(), 10*time.Second)
	defer cancel()
	out := []string{}
	for range n {
		e, err := st.Next(ctx)
		require.NoError(f, err, "after %v", out)
		out = append(out, e.Id)
	}
	return out
}

func (f streamFixture) quiet(st *service.EventStream) {
	f.Helper()
	ctx, cancel := context.WithTimeout(f.Context(), 50*time.Millisecond)
	defer cancel()
	_, err := st.Next(ctx)
	assert.ErrorIs(f, err, context.DeadlineExceeded)
}

func idRange(from, to int) []string {
	out := []string{}
	for i := from; i <= to; i++ {
		out = append(out, strconv.Itoa(i))
	}
	return out
}

func TestEventStream_NewClientsStartFromNow(t *testing.T) {
	f := setupStreams(t)
	f.add(2)
	st := f.open("", "")
	last, reset := st.Reset()
	assert.True(t, reset)
	assert.Equal(t, "3", last)
	f.quiet(st)
	f.add(2)
	assert.Equal(t, idRange(4, 5), f.next(st, 2), "it goes on after a timeout")
	f.quiet(st)
}

func TestEventStream_BeforeTheFirstEvent(t *testing.T) {
	s := testsupport.NewStore(t)
	d := events.NewDispatcher(s, time.Hour)
	require.NoError(t, d.Start(t.Context()))
	defer d.Stop()
	f := streamFixture{fixture{T: t}, s, d, service.NewEventStreamService(s, d)}
	last, reset := f.open("", "").Reset()
	assert.True(t, reset)
	assert.Equal(t, "0", last)
	f.fixture = fixtureOn(t, s)
	st := f.open("0", "")
	_, reset = st.Reset()
	assert.False(t, reset)
	assert.Equal(t, idRange(1, 1), f.next(st, 1))
}

func TestEventStream_Resumes(t *testing.T) {
	f := setupStreams(t)
	f.add(249) // several pages
	st := f.open("20", "")
	_, reset := st.Reset()
	assert.False(t, reset)
	assert.Equal(t, idRange(21, 30), f.next(st, 10))
	f.add(5) // while it catches up
	assert.Equal(t, idRange(31, 255), f.next(st, 225))
	f.quiet(st)

	st = f.open("255", "")
	_, reset = st.Reset()
	assert.False(t, reset, "nothing was missed")
	f.add(1)
	assert.Equal(t, idRange(256, 256), f.next(st, 1))
}

func TestEventStream_ResetsWhenItCantResume(t *testing.T) {
	f := setupStreams(t)
	resets := func(after, newest string) {
		t.Helper()
		st := f.open(after, "")
		last, reset := st.Reset()
		assert.True(t, reset, "after %q", after)
		assert.Equal(t, newest, last)
		f.quiet(st)
	}
	f.add(3)
	for _, after := range []string{"5", "x", "-1", "99999999999999999999", " 4"} {
		resets(after, "4")
	}

	pruner := events.NewDispatcher(f.store, time.Nanosecond)
	require.NoError(t, pruner.Start(t.Context()))
	require.Eventually(t, func() bool { return len(f.history("")) == 1 }, 5*time.Second, 5*time.Millisecond)
	pruner.Stop()
	resets("0", "4")
	resets("2", "4")
	for _, after := range []string{"3", "4"} {
		_, reset := f.open(after, "").Reset()
		assert.False(t, reset, "nothing after %s was deleted", after)
	}
}

func TestEventStream_ResetsWhenTooMuchWasMissed(t *testing.T) {
	f := setupStreams(t)
	require.NoError(t, f.store.Tx(t.Context(), func(q *storage.Queries) error {
		for range 1000 {
			if err := events.Record(t.Context(), q, api.ProjectUpdated, "WEB", "PROJ-1", struct{}{}); err != nil {
				return err
			}
		}
		return nil
	}))
	_, reset := f.open("1", "").Reset()
	assert.False(t, reset)
	_, reset = f.open("0", "").Reset()
	assert.True(t, reset)
}

func TestEventStream_OfOneProject(t *testing.T) {
	f := setupStreams(t)
	p := f.project("API") // event 2
	f.add(1)
	_, err := f.projects.Update(t.Context(), "API", api.ProjectUpdate{Name: "x"}) // event 4
	require.NoError(t, err)

	byKey, byID := f.open("1", "api"), f.open("1", p.Id)
	assert.Equal(t, []string{"2", "4"}, f.next(byKey, 2))
	f.add(1)
	require.NoError(t, f.projects.Delete(t.Context(), "API")) // event 6
	assert.Equal(t, []string{"6"}, f.next(byKey, 1))
	assert.Equal(t, []string{"2", "4", "6"}, f.next(byID, 3))

	assert.Equal(t, []string{"4", "6"}, f.next(f.open("2", "API"), 2), "a deleted project")
}

// Clients that connect in the middle of many changes get each one once.
func TestEventStream_NoGapBetweenCatchingUpAndLive(t *testing.T) {
	f := setupStreams(t)
	const writers, each = 5, 40
	var writing, reading sync.WaitGroup
	for range writers {
		writing.Go(func() { f.add(each) })
	}
	for from := 1; from <= 20; from++ {
		reading.Go(func() {
			time.Sleep(time.Duration(from) * 3 * time.Millisecond)
			st, err := f.streams.Open(t.Context(), "1", "")
			if !assert.NoError(t, err) {
				return
			}
			defer st.Close()
			for want := 2; want <= 1+writers*each; want++ {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				e, err := st.Next(ctx)
				cancel()
				if !assert.NoError(t, err) || !assert.Equal(t, strconv.Itoa(want), e.Id) {
					return
				}
			}
		})
	}
	writing.Wait()
	reading.Wait()
}

func TestEventStream_LimitsHowManyAreOpen(t *testing.T) {
	f := setupStreams(t)
	first, err := f.streams.Open(t.Context(), "", "")
	require.NoError(t, err)
	for range service.MaxEventStreams - 1 {
		f.open("", "")
	}
	_, err = f.streams.Open(t.Context(), "", "")
	var e *service.Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, service.CodeUnavailable, e.Code)
	first.Close()
	f.open("", "")
}

func TestEventStream_Ends(t *testing.T) {
	f := setupStreams(t)
	slow, quick := f.open("", ""), f.dispatcher.Subscribe(600)
	require.NoError(t, f.store.Tx(t.Context(), func(q *storage.Queries) error {
		for range 600 { // more than it holds for a client
			if err := events.Record(t.Context(), q, api.ProjectUpdated, "WEB", "PROJ-1", struct{}{}); err != nil {
				return err
			}
		}
		return nil
	}))
	for range 600 {
		<-quick.C
	}
	got := 0
	for {
		_, err := slow.Next(t.Context())
		if err != nil {
			assert.Equal(t, io.EOF, err)
			break
		}
		got++
	}
	assert.Less(t, got, 600)

	st := f.open("", "")
	f.dispatcher.Stop()
	_, err := st.Next(t.Context())
	assert.Equal(t, io.EOF, err)
}
