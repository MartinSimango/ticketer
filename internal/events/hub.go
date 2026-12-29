package events

import (
	"context"
	"log/slog"
	"sync"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// Subscription receives events as they happen, for live updates.
type Subscription struct {
	// C gets every event committed after Subscribe, in order, and maybe a few
	// from just before. It is closed when the subscriber falls behind, after
	// Close, and when the dispatcher stops. To miss nothing, subscribe first,
	// then list the events after the last id seen, then read C and skip ids up
	// to the last one listed.
	C <-chan api.Event

	c   chan api.Event
	hub *hub
}

// Subscribe starts a subscription. One that has more than buffer events
// waiting is dropped, so it never slows down anything else.
func (d *Dispatcher) Subscribe(buffer int) *Subscription {
	c := make(chan api.Event, buffer)
	s := &Subscription{C: c, c: c, hub: &d.hub}
	d.hub.mu.Lock()
	defer d.hub.mu.Unlock()
	if d.hub.closed {
		close(c)
		return s
	}
	d.hub.subs[s] = struct{}{}
	return s
}

// Close ends the subscription.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.drop(s)
}

// hub sends new events to the subscriptions. It reads them back from the
// database, which gives them in order whichever goroutine committed them.
type hub struct {
	store *storage.Store
	wake  chan struct{}
	last  int64 // id of the last event sent, or skipped for lack of subscriptions

	mu     sync.Mutex
	subs   map[*Subscription]struct{}
	closed bool
}

func newHub(store *storage.Store) hub {
	return hub{store: store, wake: make(chan struct{}, 1), subs: make(map[*Subscription]struct{})}
}

func (h *hub) run(ctx context.Context) {
	defer h.close()
	for {
		if err := h.sendNew(ctx); err != nil && ctx.Err() == nil {
			slog.Error("can't read new events", "error", err)
		}
		if !pause(ctx, h.wake, pollInterval) {
			return
		}
	}
}

func (h *hub) sendNew(ctx context.Context) error {
	// The order matters: with nobody subscribed after this read, the events up
	// to newest are of no use to later subscribers either.
	newest, err := h.store.LastEventID(ctx)
	if err != nil {
		return err
	}
	if h.idle() {
		h.last = max(h.last, newest)
		return nil
	}
	for h.last < newest {
		rows, err := h.store.ListEvents(ctx, db.ListEventsParams{After: h.last, Max: 100})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		for _, row := range rows {
			h.last = row.ID
			e, err := FromRow(row)
			if err != nil {
				return err
			}
			h.send(e)
		}
	}
	return nil
}

func (h *hub) idle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs) == 0
}

func (h *hub) send(e api.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		select {
		case s.c <- e:
		default:
			h.drop(s)
		}
	}
}

// drop ends a subscription, if it hasn't ended yet. h.mu must be held.
func (h *hub) drop(s *Subscription) {
	if _, ok := h.subs[s]; ok {
		delete(h.subs, s)
		close(s.c)
	}
}

func (h *hub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for s := range h.subs {
		h.drop(s)
	}
}
