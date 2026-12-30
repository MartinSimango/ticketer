//go:build unit

// The tests use a real database and real receivers on this machine. Those
// about retries run in synctest bubbles, where hours take no time. The
// receiver is then started outside the bubble, because time in a bubble stands
// still while something in it waits for the network. So a test about slow
// receivers needs real time, and keeps it short.
package webhooks_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/testsupport"
	"github.com/MartinSimango/ticketer/internal/webhooks"
)

const month = 30 * 24 * time.Hour

type request struct {
	http.Header
	body string
	at   time.Time
}

// receiver records the requests it gets.
type receiver struct {
	url string
	mu  sync.Mutex
	got []request
}

// receive starts a receiver. answer may be nil, for a plain 200; n counts the
// requests from 1.
func receive(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, n int)) *receiver {
	t.Helper()
	rec := &receiver{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.mu.Lock()
		rec.got = append(rec.got, request{r.Header.Clone(), string(body), time.Now()})
		n := len(rec.got)
		rec.mu.Unlock()
		if answer != nil {
			answer(w, r, n)
		}
	}))
	t.Cleanup(s.Close)
	rec.url = s.URL + "/hook"
	return rec
}

func status(code int) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, _ *http.Request, _ int) { w.WriteHeader(code) }
}

// hang never answers, until the client gives up.
func hang(_ http.ResponseWriter, r *http.Request, _ int) { <-r.Context().Done() }

func (r *receiver) requests() []request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.got)
}

// eventIDs are the ids of the events received, in order, repeats included.
func (r *receiver) eventIDs() []string {
	ids := []string{}
	for _, q := range r.requests() {
		ids = append(ids, q.Get("X-Ticketer-Event-Id"))
	}
	return ids
}

type fixture struct {
	*testing.T
	path       string
	store      *storage.Store
	sender     *webhooks.Sender
	dispatcher *events.Dispatcher
	projects   *service.ProjectService
	tickets    *service.TicketService
	hooks      *service.WebhookService
}

// start opens the database at path and starts sending. Stop it before a bubble
// ends.
func start(t *testing.T, path string, opts safehttp.Options, retention time.Duration) *fixture {
	t.Helper()
	store, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	store.OneConnection()
	client := safehttp.New(opts)
	sender := webhooks.NewSender(store, client, "v1.2.3", retention)
	f := &fixture{
		T: t, path: path, store: store, sender: sender, dispatcher: events.NewDispatcher(store, retention, sender),
		projects: service.NewProjectService(store), tickets: service.NewTicketService(store),
		hooks: service.NewWebhookService(store, client, sender),
	}
	require.NoError(t, f.dispatcher.Start(t.Context()))
	require.NoError(t, sender.Start(t.Context()))
	return f
}

func (f *fixture) stop() {
	f.dispatcher.Stop()
	f.sender.Stop()
	_ = f.store.Close()
}

// setup starts with a project WEB, whose creation is event 1, in real time.
func setup(t *testing.T, opts safehttp.Options) *fixture {
	t.Helper()
	f := start(t, filepath.Join(t.TempDir(), "ticketer.db"), opts, month)
	t.Cleanup(f.stop)
	f.project("WEB")
	return f
}

// bubble is setup for a test in virtual time.
func bubble(t *testing.T, test func(t *testing.T, f *fixture)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		f := start(t, filepath.Join(t.TempDir(), "ticketer.db"), safehttp.Options{}, month)
		defer f.stop()
		f.project("WEB")
		test(t, f)
	})
}

func (f *fixture) project(key string) {
	f.Helper()
	_, err := f.projects.Create(f.Context(), api.ProjectCreate{Key: key, Name: key})
	require.NoError(f, err)
}

// add creates n tickets, which makes n events.
func (f *fixture) add(n int) {
	f.Helper()
	for range n {
		_, err := f.tickets.Create(f.Context(), api.TicketCreate{Project: "WEB", Title: "x <b>"})
		require.NoError(f, err)
	}
}

func (f *fixture) move(id, to string) {
	f.Helper()
	_, err := f.tickets.Move(f.Context(), id, api.TicketMove{Status: to})
	require.NoError(f, err)
}

// write changes the database directly. Writing outside Tx would make the others
// wait inside SQLite, which a bubble can't see.
func (f *fixture) write(fn func(q *storage.Queries) error) {
	f.Helper()
	require.NoError(f, f.store.Tx(f.Context(), fn))
}

func (f *fixture) hook(in api.WebhookCreate) string {
	f.Helper()
	if in.EventTypes == nil {
		in.EventTypes = []string{"*"}
	}
	w, err := f.hooks.Create(f.Context(), in)
	require.NoError(f, err)
	return w.Id
}

func (f *fixture) update(id string, in api.WebhookUpdate) {
	f.Helper()
	_, err := f.hooks.Update(f.Context(), id, in)
	require.NoError(f, err)
}

// log returns a webhook's deliveries, oldest first.
func (f *fixture) log(id string) []api.WebhookDelivery {
	f.Helper()
	limit := 500
	ds, err := f.hooks.Deliveries(f.Context(), id, service.DeliveryFilter{Limit: &limit})
	require.NoError(f, err)
	slices.Reverse(ds)
	return ds
}

func ids(from, to int) []string {
	out := []string{}
	for i := from; i <= to; i++ {
		out = append(out, strconv.Itoa(i))
	}
	return out
}

func eventually(t *testing.T, condition func() bool, msg string) {
	t.Helper()
	require.Eventually(t, condition, 30*time.Second, 2*time.Millisecond, msg)
}

func TestDelivery(t *testing.T) {
	r := receive(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "thanks")
	})
	unsigned := receive(t, nil)
	bubble(t, func(t *testing.T, f *fixture) {
		id := f.hook(api.WebhookCreate{Url: r.url, Secret: new("s3cret"), Headers: &map[string]string{"x-env": "test"}})
		f.hook(api.WebhookCreate{Url: unsigned.url})
		f.add(3)
		synctest.Wait()

		assert.Equal(t, ids(2, 4), r.eventIDs(), "in order, from when the webhook was made")
		require.Len(t, unsigned.requests(), 3)
		assert.NotContains(t, unsigned.requests()[0].Header, "X-Ticketer-Signature")
		history, err := service.NewEventService(f.store).List(t.Context(), service.EventFilter{After: "1"})
		require.NoError(t, err)
		log := f.log(id)
		require.Len(t, log, 3)
		for i, q := range r.requests() {
			want, err := json.Marshal(history[i])
			require.NoError(t, err)
			assert.JSONEq(t, string(want), q.body, "the event as the API shows it")
			assert.Equal(t, "application/json", q.Get("Content-Type"))
			assert.Equal(t, "Ticketer/v1.2.3", q.Get("User-Agent"))
			assert.Equal(t, "test", q.Get("X-Env"))
			assert.Equal(t, "ticket.created", q.Get("X-Ticketer-Event"))
			assert.Equal(t, log[i].Id, q.Get("X-Ticketer-Delivery"))
			timestamp := q.Get("X-Ticketer-Timestamp")
			assert.Equal(t, strconv.FormatInt(time.Now().Unix(), 10), timestamp)
			mac := hmac.New(sha256.New, []byte("s3cret"))
			mac.Write([]byte(timestamp + "." + q.body))
			assert.Equal(t, "sha256="+hex.EncodeToString(mac.Sum(nil)), q.Get("X-Ticketer-Signature"))

			d := log[i]
			assert.Equal(t, api.DeliverySucceeded, d.Status)
			assert.Equal(t, api.DeliveryForEvent, d.Reason)
			assert.Equal(t, history[i].Id, d.EventId)
			assert.Equal(t, 1, d.Attempts)
			assert.Equal(t, 202, *d.StatusCode)
			assert.Equal(t, "thanks", *d.ResponseBody)
			assert.Nil(t, d.Error)
			assert.Nil(t, d.NextAttemptAt)
			assert.NotNil(t, d.LastAttemptAt)
			assert.NotNil(t, d.DurationMs)
		}
	})
}

func TestFilters(t *testing.T) {
	all, moves, web, done, doneOrAny := receive(t, nil), receive(t, nil), receive(t, nil), receive(t, nil), receive(t, nil)
	bubble(t, func(t *testing.T, f *fixture) {
		f.project("API") // event 2
		f.hook(api.WebhookCreate{Url: all.url})
		f.hook(api.WebhookCreate{Url: moves.url, EventTypes: []string{"ticket.moved", "project.deleted"}})
		f.hook(api.WebhookCreate{Url: web.url, Project: new("web")})
		f.hook(api.WebhookCreate{Url: done.url, EventTypes: []string{"ticket.moved"}, ToColumn: new("done")})
		f.hook(api.WebhookCreate{Url: doneOrAny.url, ToColumn: new("done")})
		f.add(2) // 3, 4
		_, err := f.tickets.Create(t.Context(), api.TicketCreate{Project: "API", Title: "x"})
		require.NoError(t, err)   // 5
		f.move("WEB-001", "todo") // 6
		f.move("WEB-001", "done") // 7
		f.move("API-001", "done") // 8
		f.move("WEB-002", "done") // 9
		_, err = f.tickets.Move(t.Context(), "WEB-002", api.TicketMove{Status: "done", Position: new(0)})
		require.NoError(t, err)                                   // 10, within the column
		require.NoError(t, f.projects.Delete(t.Context(), "WEB")) // 11
		synctest.Wait()

		assert.Equal(t, ids(3, 11), all.eventIDs())
		assert.Equal(t, ids(6, 11), moves.eventIDs())
		assert.Equal(t, []string{"3", "4", "6", "7", "9", "10", "11"}, web.eventIDs())
		assert.Equal(t, []string{"7", "8", "9"}, done.eventIDs(), "only tickets that came into the column")
		assert.Equal(t, []string{"3", "4", "5", "7", "8", "9", "11"}, doneOrAny.eventIDs(), "other types aren't affected")
	})
}

func TestRetries(t *testing.T) {
	t.Run("500, then success", func(t *testing.T) {
		r := receive(t, func(w http.ResponseWriter, _ *http.Request, n int) {
			if n == 1 {
				w.WriteHeader(http.StatusInternalServerError)
			}
		})
		bubble(t, func(t *testing.T, f *fixture) {
			id := f.hook(api.WebhookCreate{Url: r.url, Secret: new("k")})
			f.add(1)
			synctest.Wait()
			d := f.log(id)[0]
			assert.Equal(t, api.DeliveryPending, d.Status)
			assert.Equal(t, 500, *d.StatusCode)
			assert.Equal(t, "the receiver answered 500", *d.Error)
			assert.NotNil(t, d.NextAttemptAt)
			f.add(1)
			synctest.Wait()
			assert.Equal(t, []string{"2", "3"}, r.eventIDs(), "the next event doesn't wait for the retry")

			time.Sleep(time.Second)
			synctest.Wait()
			d = f.log(id)[0]
			assert.Equal(t, api.DeliverySucceeded, d.Status)
			assert.Equal(t, 2, d.Attempts)
			assert.Nil(t, d.Error)
			q := r.requests()
			require.Len(t, q, 3)
			assert.Equal(t, q[0].Get("X-Ticketer-Delivery"), q[2].Get("X-Ticketer-Delivery"))
			assert.NotEqual(t, q[0].Get("X-Ticketer-Delivery"), q[1].Get("X-Ticketer-Delivery"))
			assert.Equal(t, q[0].body, q[2].body)
		})
	})

	t.Run("with longer and longer waits, up to the limit", func(t *testing.T) {
		r := receive(t, status(503))
		var at []time.Time
		bubble(t, func(t *testing.T, f *fixture) {
			id := f.hook(api.WebhookCreate{Url: r.url})
			f.add(1)
			for range 9 {
				synctest.Wait()
				d := f.log(id)[0]
				last, err := time.Parse(time.RFC3339, *d.LastAttemptAt)
				require.NoError(t, err)
				at = append(at, last)
				if d.NextAttemptAt == nil {
					break
				}
				next, err := time.Parse(time.RFC3339, *d.NextAttemptAt)
				require.NoError(t, err)
				time.Sleep(time.Until(next) + time.Millisecond)
			}
			d := f.log(id)[0]
			assert.Equal(t, api.DeliveryFailed, d.Status)
			assert.Equal(t, 9, d.Attempts, "the default is 8 retries")
			time.Sleep(3 * time.Hour)
			synctest.Wait()
			assert.Len(t, r.requests(), 9)
		})
		require.Len(t, at, 9)
		for i, longest := range []time.Duration{1, 4, 16, 64, 256, 1024, 3600, 3600} {
			wait := at[i+1].Sub(at[i])
			assert.LessOrEqual(t, wait, longest*time.Second+10*time.Millisecond, "wait %d", i+1)
			assert.GreaterOrEqual(t, wait, longest*time.Second/2-10*time.Millisecond, "wait %d", i+1)
		}
	})

	for name, tc := range map[string]struct {
		answer func(http.ResponseWriter, *http.Request, int)
		tries  int
		error  string
	}{
		"408":                      {status(408), 3, "the receiver answered 408"},
		"429":                      {status(429), 3, "the receiver answered 429"},
		"502":                      {status(502), 3, "the receiver answered 502"},
		"400 isn't retried":        {status(400), 1, "the receiver answered 400"},
		"410 isn't retried":        {status(410), 1, "the receiver answered 410"},
		"304 isn't retried":        {status(304), 1, "the receiver answered 304; redirects are not followed"},
		"a redirect isn't retried": {func(w http.ResponseWriter, r *http.Request, _ int) { http.Redirect(w, r, "/elsewhere", 307) }, 1, "the receiver answered 307; redirects are not followed"},
		"a broken answer": {func(w http.ResponseWriter, _ *http.Request, _ int) {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
		}, 3, "EOF"},
	} {
		t.Run(name, func(t *testing.T) {
			r := receive(t, tc.answer)
			bubble(t, func(t *testing.T, f *fixture) {
				id := f.hook(api.WebhookCreate{Url: r.url, RetryLimit: new(2)})
				f.add(1)
				time.Sleep(time.Hour)
				synctest.Wait()
				d := f.log(id)[0]
				assert.Equal(t, api.DeliveryFailed, d.Status)
				assert.Equal(t, tc.tries, d.Attempts)
				assert.Equal(t, tc.error, *d.Error)
				assert.Len(t, r.requests(), tc.tries)
			})
		})
	}

	t.Run("a receiver that is down", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		require.NoError(t, l.Close())
		bubble(t, func(t *testing.T, f *fixture) {
			id := f.hook(api.WebhookCreate{Url: "http://" + l.Addr().String(), RetryLimit: new(1)})
			f.add(1)
			time.Sleep(time.Hour)
			synctest.Wait()
			d := f.log(id)[0]
			assert.Equal(t, 2, d.Attempts)
			assert.Contains(t, *d.Error, testsupport.Refused)
			assert.Nil(t, d.StatusCode)
		})
	})
}

func TestRetryAfter(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"120":                           2 * time.Minute,
		"Sat, 01 Jan 2000 00:10:00 GMT": 10 * time.Minute, // bubbles start at midnight
		"99999999999":                   time.Hour,
		"Sat, 01 Jan 2022 00:00:00 GMT": time.Hour,
		"0":                             time.Second, // no less than usual
		"-5":                            time.Second,
		"soon":                          time.Second,
	} {
		t.Run(value, func(t *testing.T) {
			r := receive(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
				w.Header().Set("Retry-After", value)
				w.WriteHeader(http.StatusTooManyRequests)
			})
			bubble(t, func(t *testing.T, f *fixture) {
				id := f.hook(api.WebhookCreate{Url: r.url})
				f.add(1)
				synctest.Wait()
				next, err := time.Parse(time.RFC3339, *f.log(id)[0].NextAttemptAt)
				require.NoError(t, err)
				assert.LessOrEqual(t, time.Until(next), want)
				assert.Greater(t, time.Until(next), want/2-10*time.Millisecond)
				if want > time.Second {
					assert.InDelta(t, want, time.Until(next), float64(time.Second))
				}
			})
		})
	}
}

func TestReceiverThatNeverAnswers(t *testing.T) {
	r := receive(t, hang)
	f := setup(t, safehttp.Options{Timeout: 100 * time.Millisecond})
	id := f.hook(api.WebhookCreate{Url: r.url, RetryLimit: new(0)})
	f.add(1)
	eventually(t, func() bool { l := f.log(id); return len(l) == 1 && l[0].Status == api.DeliveryFailed }, "gave up")
	assert.Contains(t, *f.log(id)[0].Error, "no answer within 100ms")
	assert.GreaterOrEqual(t, *f.log(id)[0].DurationMs, 100)
}

func TestRefusedAddresses(t *testing.T) {
	r := receive(t, nil)
	port := r.url[strings.LastIndex(r.url, ":")+1 : strings.LastIndex(r.url, "/")]
	own, err := strconv.Atoi(port)
	require.NoError(t, err)
	f := setup(t, safehttp.Options{OwnPort: own})
	// The name is fine when the webhook is made. What it resolves to isn't.
	id := f.hook(api.WebhookCreate{Url: "http://localhost:" + port + "/api/v1/projects"})
	f.add(1)
	eventually(t, func() bool { l := f.log(id); return len(l) == 1 && l[0].Status == api.DeliveryFailed }, "failed for good")
	assert.Equal(t, 1, f.log(id)[0].Attempts)
	assert.Contains(t, *f.log(id)[0].Error, "it is Ticketer itself")
	assert.Empty(t, r.requests())
}

func TestDisabledAndDeleted(t *testing.T) {
	r := receive(t, func(w http.ResponseWriter, _ *http.Request, n int) {
		if n <= 2 {
			w.WriteHeader(500)
		}
	})
	bubble(t, func(t *testing.T, f *fixture) {
		id := f.hook(api.WebhookCreate{Url: r.url})
		f.add(1) // event 2
		synctest.Wait()
		f.update(id, api.WebhookUpdate{Enabled: new(false)})
		f.add(1) // event 3
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, []string{"2"}, r.eventIDs(), "no retries, and nothing new")
		assert.Len(t, f.log(id), 1)
		_, err := f.hooks.Redeliver(t.Context(), id, f.log(id)[0].Id)
		assert.ErrorContains(t, err, "disabled")

		f.update(id, api.WebhookUpdate{Enabled: new(true)})
		synctest.Wait()
		assert.Equal(t, []string{"2", "2"}, r.eventIDs(), "goes on at once")
		assert.Equal(t, 2, f.log(id)[0].Attempts)

		require.NoError(t, f.hooks.Delete(t.Context(), id))
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Len(t, r.requests(), 2)
		left, err := f.store.ListDeliveries(t.Context(), db.ListDeliveriesParams{WebhookID: 1, Max: 10})
		require.NoError(t, err)
		assert.Empty(t, left)
	})
}

func TestDisabledFromTheStart(t *testing.T) {
	r := receive(t, nil)
	bubble(t, func(t *testing.T, f *fixture) {
		id := f.hook(api.WebhookCreate{Url: r.url, Enabled: new(false)})
		f.add(2)
		synctest.Wait()
		assert.Empty(t, f.log(id))
		d, err := f.hooks.Test(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, api.DeliverySucceeded, d.Status, "it can still be tested")
	})
}

// With a receiver that never answers, everything else goes on as usual.
func TestSlowReceiversHoldUpNobody(t *testing.T) {
	timed := func(f *fixture) time.Duration {
		f.add(1)
		began := time.Now()
		for i := range 100 {
			f.move("WEB-001", []string{"done", "todo"}[i%2])
		}
		return time.Since(began)
	}
	without := timed(setup(t, safehttp.Options{}))

	slow, good := receive(t, hang), receive(t, nil)
	f := setup(t, safehttp.Options{Timeout: time.Minute})
	slowID := f.hook(api.WebhookCreate{Url: slow.url})
	f.hook(api.WebhookCreate{Url: good.url})
	with := timed(f)
	t.Logf("100 moves: %s without webhooks, %s with a receiver that hangs and one that works", without, with)
	assert.Less(t, with, 5*without+2*time.Second)

	eventually(t, func() bool { return len(good.requests()) == 101 }, "the other webhook gets everything")
	assert.Equal(t, ids(2, 102), good.eventIDs(), "in order")
	assert.Equal(t, []string{"2"}, slow.eventIDs(), "one request at a time")
	eventually(t, func() bool { return len(f.log(slowID)) == 101 }, "the others wait")
}

func TestConcurrencyIsBounded(t *testing.T) {
	const hooks = 20
	var mu sync.Mutex
	var active, most int
	busy, overlap := map[string]bool{}, false
	r := receive(t, func(_ http.ResponseWriter, r *http.Request, _ int) {
		name := r.Header.Get("X-Hook")
		mu.Lock()
		active++
		most = max(most, active)
		overlap = overlap || busy[name]
		busy[name] = true
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		active--
		busy[name] = false
		mu.Unlock()
	})
	f := setup(t, safehttp.Options{})
	for i := range hooks {
		f.hook(api.WebhookCreate{Url: r.url, Headers: &map[string]string{"X-Hook": strconv.Itoa(i)}})
	}
	f.add(5)
	eventually(t, func() bool { return len(r.requests()) == hooks*5 }, "all delivered")
	mu.Lock()
	defer mu.Unlock()
	assert.LessOrEqual(t, most, 16)
	assert.Greater(t, most, 4, "but not one after the other")
	assert.False(t, overlap, "one at a time per webhook")
	perHook := map[string][]string{}
	for _, q := range r.requests() {
		perHook[q.Get("X-Hook")] = append(perHook[q.Get("X-Hook")], q.Get("X-Ticketer-Event-Id"))
	}
	assert.Len(t, perHook, hooks)
	for name, got := range perHook {
		assert.Equal(t, ids(2, 6), got, "webhook %s", name)
	}
	// Webhooks take turns. Requests started together can arrive in any order.
	first := map[string]bool{}
	for _, q := range r.requests()[:hooks+16] {
		first[q.Get("X-Hook")] = true
	}
	assert.Len(t, first, hooks)
}

func TestRestartWithPendingDeliveries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ticketer.db")
	var working sync.Map
	r := receive(t, func(w http.ResponseWriter, r *http.Request, n int) {
		if _, ok := working.Load("yes"); !ok {
			hang(w, r, n)
		}
	})
	f := start(t, path, safehttp.Options{Timeout: time.Minute}, month)
	f.project("WEB")
	id := f.hook(api.WebhookCreate{Url: r.url})
	f.add(2)
	eventually(t, func() bool { return len(r.requests()) == 1 && len(f.log(id)) == 2 }, "one in progress and one waiting")
	began := time.Now()
	f.stop()
	assert.Less(t, time.Since(began), 2*time.Second, "requests in progress are cancelled")

	working.Store("yes", true)
	f = start(t, path, safehttp.Options{}, month)
	defer f.stop()
	eventually(t, func() bool { return len(r.requests()) == 3 }, "sent after the restart")
	assert.Equal(t, []string{"2", "2", "3"}, r.eventIDs())
	assert.Equal(t, r.requests()[0].Get("X-Ticketer-Delivery"), r.requests()[1].Get("X-Ticketer-Delivery"))
	eventually(t, func() bool { return f.log(id)[1].Status == api.DeliverySucceeded }, "logged")
	assert.Equal(t, 1, f.log(id)[0].Attempts, "the cancelled one doesn't count")
}

func TestRetriesSurviveARestart(t *testing.T) {
	r := receive(t, func(w http.ResponseWriter, _ *http.Request, n int) {
		if n == 1 {
			w.Header().Set("Retry-After", "600")
			w.WriteHeader(503)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "ticketer.db")
		f := start(t, path, safehttp.Options{}, month)
		f.project("WEB")
		id := f.hook(api.WebhookCreate{Url: r.url})
		f.add(1)
		synctest.Wait()
		f.stop()

		f = start(t, path, safehttp.Options{}, month)
		defer f.stop()
		time.Sleep(9 * time.Minute)
		synctest.Wait()
		assert.Len(t, r.requests(), 1, "still waiting")
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		assert.Len(t, r.requests(), 2)
		assert.Equal(t, 2, f.log(id)[0].Attempts)
	})
}

// The dispatcher can lag behind, or retry an event hours later.
func TestOldEventsAreNotForNewWebhooks(t *testing.T) {
	r := receive(t, nil)
	bubble(t, func(t *testing.T, f *fixture) {
		f.add(1)
		history, err := service.NewEventService(f.store).List(t.Context(), service.EventFilter{})
		require.NoError(t, err)
		id := f.hook(api.WebhookCreate{Url: r.url})
		require.NoError(t, f.sender.Handle(t.Context(), history[1]))

		f.update(id, api.WebhookUpdate{Enabled: new(false)})
		f.add(1)
		history, err = service.NewEventService(f.store).List(t.Context(), service.EventFilter{})
		require.NoError(t, err)
		f.update(id, api.WebhookUpdate{Enabled: new(true)})
		require.NoError(t, f.sender.Handle(t.Context(), history[2]))
		f.add(1)
		synctest.Wait()
		assert.Equal(t, []string{"4"}, r.eventIDs())
	})
}

func TestEventDeliveredTwiceIsSentOnce(t *testing.T) {
	r := receive(t, nil)
	bubble(t, func(t *testing.T, f *fixture) {
		id := f.hook(api.WebhookCreate{Url: r.url})
		f.add(1)
		synctest.Wait()
		history, err := service.NewEventService(f.store).List(t.Context(), service.EventFilter{After: "1"})
		require.NoError(t, err)
		require.NoError(t, f.sender.Handle(t.Context(), history[0]))
		synctest.Wait()
		assert.Len(t, f.log(id), 1)
		assert.Len(t, r.requests(), 1)
	})
}

func TestRedeliver(t *testing.T) {
	r := receive(t, func(w http.ResponseWriter, _ *http.Request, n int) {
		if n == 1 {
			w.WriteHeader(400)
		}
	})
	bubble(t, func(t *testing.T, f *fixture) {
		id := f.hook(api.WebhookCreate{Url: r.url})
		other := f.hook(api.WebhookCreate{Url: r.url, Enabled: new(false)})
		f.add(1)
		synctest.Wait()
		f.write(func(q *storage.Queries) error {
			_, err := q.DeleteOldEvents(t.Context(), db.DeleteOldEventsParams{Before: 100, Since: "9999"})
			return err
		})

		old := f.log(id)[0]
		repeat, err := f.hooks.Redeliver(t.Context(), id, old.Id)
		require.NoError(t, err)
		assert.Equal(t, api.DeliveryRepeated, repeat.Reason)
		assert.Equal(t, api.DeliveryPending, repeat.Status)
		assert.Zero(t, repeat.Attempts)
		synctest.Wait()
		q := r.requests()
		require.Len(t, q, 2)
		assert.Equal(t, q[0].body, q[1].body, "although the event is gone")
		assert.Equal(t, repeat.Id, q[1].Get("X-Ticketer-Delivery"))
		log := f.log(id)
		require.Len(t, log, 2)
		assert.Equal(t, old, log[0], "unchanged")
		assert.Equal(t, api.DeliverySucceeded, log[1].Status)

		for _, tc := range [][2]string{{id, "99"}, {id, "x"}, {"99", old.Id}, {"x", old.Id}} {
			_, err := f.hooks.Redeliver(t.Context(), tc[0], tc[1])
			assert.ErrorContains(t, err, "not found")
		}
		f.update(other, api.WebhookUpdate{Enabled: new(true)})
		_, err = f.hooks.Redeliver(t.Context(), other, old.Id)
		assert.ErrorContains(t, err, "not found", "it belongs to another webhook")
	})
}

func TestTest(t *testing.T) {
	t.Run("whatever the filters, once", func(t *testing.T) {
		r := receive(t, status(500))
		bubble(t, func(t *testing.T, f *fixture) {
			id := f.hook(api.WebhookCreate{Url: r.url, EventTypes: []string{"project.deleted"}, Project: new("WEB"), Secret: new("k")})
			d, err := f.hooks.Test(t.Context(), id)
			require.NoError(t, err)
			assert.Equal(t, api.DeliveryFailed, d.Status)
			assert.Equal(t, api.DeliveryForTest, d.Reason)
			assert.Equal(t, 500, *d.StatusCode)
			time.Sleep(time.Hour)
			synctest.Wait()
			require.Len(t, r.requests(), 1)
			assert.Equal(t, []api.WebhookDelivery{*d}, f.log(id))
			q := r.requests()[0]
			assert.Equal(t, "webhook.test", q.Get("X-Ticketer-Event"))
			assert.NotEmpty(t, q.Get("X-Ticketer-Signature"))
			assert.JSONEq(t, `{"id":"0","type":"webhook.test","timestamp":"`+d.CreatedAt+`","entity_id":"1","version":1,"origin":"api","depth":0,"data":{"message":"This is a test from Ticketer."}}`, q.body)
		})
	})
	t.Run("stopping doesn't wait for it", func(t *testing.T) {
		r := receive(t, hang)
		path := filepath.Join(t.TempDir(), "ticketer.db")
		f := start(t, path, safehttp.Options{Timeout: time.Minute}, month)
		defer func() { _ = f.store.Close() }()
		id := f.hook(api.WebhookCreate{Url: r.url})
		time.AfterFunc(50*time.Millisecond, func() { f.dispatcher.Stop(); f.sender.Stop() })
		d, err := f.hooks.Test(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, api.DeliveryFailed, d.Status)
		assert.Equal(t, "interrupted", *d.Error)
	})
	t.Run("one cut off by a crash isn't pending forever", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ticketer.db")
			f := start(t, path, safehttp.Options{}, month)
			id := f.hook(api.WebhookCreate{Url: "http://localhost:1"})
			f.write(func(q *storage.Queries) error {
				_, err := q.CreateTestDelivery(t.Context(), db.CreateTestDeliveryParams{WebhookID: 1, EventID: "0", EventType: "webhook.test", Body: "{}", CreatedAt: storage.Now()})
				return err
			})
			f.stop()
			f = start(t, path, safehttp.Options{}, month)
			defer f.stop()
			assert.Equal(t, api.DeliveryFailed, f.log(id)[0].Status)
		})
	})
}

func TestTheLogIsBounded(t *testing.T) {
	t.Run("by count", func(t *testing.T) {
		r := receive(t, nil)
		bubble(t, func(t *testing.T, f *fixture) {
			id := f.hook(api.WebhookCreate{Url: r.url})
			f.write(func(q *storage.Queries) error {
				for i := range 505 {
					if err := q.QueueDelivery(t.Context(), db.QueueDeliveryParams{
						WebhookID: 1, EventID: strconv.Itoa(1000 + i), EventType: "ticket.moved", Body: "{}", Now: storage.Now(),
					}); err != nil {
						return err
					}
					if i >= 502 {
						continue // leave the last three to be sent
					}
					if err := q.SetDeliveryResult(t.Context(), db.SetDeliveryResultParams{ID: int64(i + 1), Status: "succeeded"}); err != nil {
						return err
					}
				}
				return nil
			})
			f.sender.Wake()
			synctest.Wait()
			log := f.log(id)
			assert.Len(t, log, 500)
			assert.Equal(t, "1504", log[499].EventId, "the last ones stay")
			assert.Equal(t, "1005", log[0].EventId)
			assert.Len(t, r.requests(), 3)
		})
	})
	t.Run("by age", func(t *testing.T) {
		r := receive(t, nil)
		synctest.Test(t, func(t *testing.T) {
			f := start(t, filepath.Join(t.TempDir(), "ticketer.db"), safehttp.Options{}, 6*time.Hour)
			defer f.stop()
			f.project("WEB")
			id := f.hook(api.WebhookCreate{Url: r.url})
			f.add(1)
			time.Sleep(4 * time.Hour)
			f.add(1)
			synctest.Wait()
			assert.Len(t, f.log(id), 2)
			time.Sleep(4 * time.Hour)
			synctest.Wait()
			assert.Len(t, f.log(id), 1)
		})
	})
}

// syncBuffer is a buffer that several goroutines can write to.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The receiver repeats all it got, in several ways.
func TestSecretsStayPrivate(t *testing.T) {
	var logs syncBuffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })

	const secret, token, odd = "hush-hush", "tok-12345678", `quo"te\d`
	r := receive(t, func(w http.ResponseWriter, r *http.Request, n int) {
		if n%2 == 0 { // an answer that isn't HTTP ends up in the error
			conn, _, _ := w.(http.Hijacker).Hijack()
			_, _ = fmt.Fprintf(conn, "%s %s\r\n\r\n", r.Header.Get("Authorization"), secret)
			_ = conn.Close()
			return
		}
		w.WriteHeader(500)
		// The secret crosses the point where the log cuts off.
		_, _ = fmt.Fprintf(w, "bad token %s, key %s, secret %s\n", token, r.Header.Get("X-Odd"), secret)
		_ = json.NewEncoder(w).Encode(r.Header)
		_, _ = io.WriteString(w, strings.Repeat(secret, 200))
	})
	bubble(t, func(t *testing.T, f *fixture) {
		hook, err := f.hooks.Create(t.Context(), api.WebhookCreate{
			Url: r.url, EventTypes: []string{"*"}, Secret: new(secret), RetryLimit: new(2),
			Headers: &map[string]string{"Authorization": "Bearer " + token, "X-Odd": odd},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"Authorization", "X-Odd"}, hook.HeaderNames)
		assert.True(t, hook.HasSecret)
		f.add(1)
		responses := []any{hook}
		for range 3 {
			synctest.Wait()
			responses = append(responses, f.log(hook.Id))
			time.Sleep(time.Minute)
		}
		test, err := f.hooks.Test(t.Context(), hook.Id)
		require.NoError(t, err)
		updated, err := f.hooks.Update(t.Context(), hook.Id, api.WebhookUpdate{Secret: new(secret + "2")})
		require.NoError(t, err)
		all, err := f.hooks.List(t.Context())
		require.NoError(t, err)
		history, err := service.NewEventService(f.store).List(t.Context(), service.EventFilter{})
		require.NoError(t, err)
		responses = append(responses, test, updated, all, history)

		assert.Contains(t, *f.log(hook.Id)[0].ResponseBody, "bad token [redacted], key [redacted], secret [redacted]")
		assert.LessOrEqual(t, len(*f.log(hook.Id)[0].ResponseBody), 1024)
		assert.Contains(t, logs.String(), "webhook not delivered")
		shown, err := json.Marshal(responses)
		require.NoError(t, err)
		assert.Contains(t, string(shown), "malformed HTTP", "the test covers errors that quote the receiver")
		for name, text := range map[string]string{"responses": string(shown), "logs": logs.String()} {
			for _, private := range []string{secret, "hush", token, "tok-", `quo`} {
				assert.NotContains(t, text, private, name)
			}
		}
		assert.NotContains(t, logs.String(), "/hook", "nor the URL, which can hold a token")
		assert.NotContains(t, logs.String(), "x <b>")
	})
}

func TestStopWithoutWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := start(t, filepath.Join(t.TempDir(), "ticketer.db"), safehttp.Options{}, month)
		ctx, cancel := context.WithCancel(t.Context())
		s := webhooks.NewSender(f.store, safehttp.New(safehttp.Options{}), "", month)
		require.NoError(t, s.Start(ctx))
		cancel() // is enough
		synctest.Wait()
		s.Stop()
		f.stop()
	})
}
