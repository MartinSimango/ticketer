package webhooks

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	// maxConcurrent is how many requests are sent at once, at most one per
	// webhook. Tests asked for by a user come on top.
	maxConcurrent = 16
	// keepDeliveries is how many finished deliveries a webhook's log holds.
	// The spec mentions it.
	keepDeliveries = 500
	// pollInterval is how often to look at the queue without being woken:
	// for clock changes, and after a database error.
	pollInterval  = time.Minute
	pruneInterval = time.Hour
	// stopTimeout is a safeguard, since cancelled requests end at once. It
	// runs at the same time as the server's and the event dispatcher's.
	stopTimeout = 5 * time.Second
	// maxRetryAfter is the longest wait a receiver can ask for.
	maxRetryAfter = time.Hour
)

// Sender sends webhooks.
type Sender struct {
	store     *storage.Store
	client    *safehttp.Client
	userAgent string
	retention time.Duration
	wake      chan struct{}

	stopping context.Context // done when no more requests may be sent
	stop     context.CancelFunc
	stopped  chan struct{}
}

// NewSender builds a Sender. version is Ticketer's. Deliveries older than
// retention are deleted, sent or not, since they contain events of that age.
func NewSender(store *storage.Store, client *safehttp.Client, version string, retention time.Duration) *Sender {
	s := &Sender{
		store: store, client: client, userAgent: "Ticketer/" + version, retention: retention,
		wake: make(chan struct{}, 1), stopped: make(chan struct{}),
	}
	s.stopping, s.stop = context.WithCancel(context.Background())
	return s
}

// Start sends what is queued, until Stop is called or ctx is done. A Sender
// can be started once.
func (s *Sender) Start(ctx context.Context) error {
	if err := s.store.Tx(ctx, func(q *storage.Queries) error { return q.FailInterruptedTests(ctx) }); err != nil {
		return fmt.Errorf("preparing the webhook deliveries: %w", err)
	}
	context.AfterFunc(ctx, s.stop)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		s.run(s.stopping)
	}()
	go func() {
		defer close(s.stopped)
		<-s.stopping.Done()
		select {
		case <-finished:
		case <-time.After(stopTimeout):
			slog.Warn("webhook requests didn't stop in time; they will be sent again")
		}
	}()
	return nil
}

// Stop cancels the requests in progress and waits for them to end. They are
// sent again after the next start.
func (s *Sender) Stop() {
	s.stop()
	<-s.stopped
}

// Wake makes the Sender look at the queue. Call it after a change to a webhook
// or its deliveries.
func (s *Sender) Wake() {
	select {
	case s.wake <- struct{}{}:
	default: // it is about to look anyway
	}
}

// run is the only one to start requests from the queue, so it knows which
// webhooks are busy.
func (s *Sender) run(ctx context.Context) {
	var requests sync.WaitGroup
	defer requests.Wait()
	busy := map[int64]bool{}
	lastTurn := map[int64]int{} // when each webhook was last served
	done := make(chan int64, maxConcurrent)
	var pruned time.Time

	for turn := 1; ctx.Err() == nil; turn++ {
		if time.Since(pruned) >= pruneInterval {
			s.prune(ctx)
			pruned = time.Now()
		}
		ready, wait, err := s.ready(ctx, busy)
		if err != nil && ctx.Err() == nil {
			slog.Error("can't read the webhook queue", "error", err)
		}
		// Whoever waited longest goes first, so webhooks with many deliveries
		// can't keep the others from their turn.
		slices.SortFunc(ready, func(a, b int64) int {
			return cmp.Or(cmp.Compare(lastTurn[a], lastTurn[b]), cmp.Compare(a, b))
		})
		for _, id := range ready[:min(len(ready), maxConcurrent-len(busy))] {
			busy[id], lastTurn[id] = true, turn
			requests.Go(func() {
				s.sendNext(ctx, id)
				done <- id
			})
		}
		select {
		case <-ctx.Done():
		case id := <-done:
			delete(busy, id)
		case <-s.wake:
		case <-time.After(wait):
		}
	}
}

// ready returns the webhooks that have something to send now and aren't busy,
// and how long to wait for the next one.
func (s *Sender) ready(ctx context.Context, busy map[int64]bool) (ids []int64, wait time.Duration, err error) {
	wait = pollInterval
	queued, err := s.store.ListQueuedWebhooks(ctx)
	if err != nil {
		return nil, wait, err
	}
	for _, w := range queued {
		if busy[w.WebhookID] {
			continue
		}
		due, err := time.Parse(time.RFC3339, w.Due)
		if err != nil {
			return nil, wait, err
		}
		if until := time.Until(due); until > 0 {
			wait = min(wait, until)
		} else {
			ids = append(ids, w.WebhookID)
		}
	}
	return ids, wait, nil
}

// sendNext sends a webhook's oldest delivery that is due.
func (s *Sender) sendNext(ctx context.Context, webhookID int64) {
	next, err := s.store.NextDelivery(ctx, db.NextDeliveryParams{WebhookID: webhookID, Now: storage.Now()})
	if storage.IsNotFound(err) {
		return // deleted or disabled just now
	}
	if err == nil {
		_, err = s.attempt(ctx, next.Webhook, next.WebhookDelivery)
	}
	if err != nil && ctx.Err() == nil {
		slog.Error("can't work through the webhook queue", "webhookId", webhookID, "error", err)
		// The delivery is still due. Don't send it over and over.
		select {
		case <-ctx.Done():
		case <-time.After(pollInterval):
		}
	}
}

// Test sends a sample event to a webhook, whatever its filters and even if it
// is disabled, and returns the result. It is tried only once.
func (s *Sender) Test(ctx context.Context, webhookID int64) (db.WebhookDelivery, error) {
	event := api.Event{
		Id: testEventID, Type: testEventType, Timestamp: storage.Now(), EntityId: strconv.FormatInt(webhookID, 10),
		Version: 1, Origin: events.OriginAPI,
	}
	if err := event.Data.UnmarshalJSON([]byte(`{"message":"This is a test from Ticketer."}`)); err != nil {
		return db.WebhookDelivery{}, err
	}
	body, err := json.Marshal(event)
	if err != nil {
		return db.WebhookDelivery{}, err
	}
	var hook db.Webhook
	var delivery db.WebhookDelivery
	if err := s.store.Tx(ctx, func(q *storage.Queries) (err error) {
		if hook, err = q.GetWebhook(ctx, webhookID); err != nil {
			return err
		}
		delivery, err = q.CreateTestDelivery(ctx, db.CreateTestDeliveryParams{
			WebhookID: webhookID, EventID: testEventID, EventType: testEventType, Body: string(body), CreatedAt: storage.Now(),
		})
		return err
	}); err != nil {
		return delivery, err
	}
	// The daemon must not wait for the receiver when it stops.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.stopping, cancel)()
	return s.attempt(ctx, hook, delivery)
}

// attempt sends a delivery and stores the result. If ctx ends first, a queued
// delivery stays as it was.
func (s *Sender) attempt(ctx context.Context, w db.Webhook, d db.WebhookDelivery) (db.WebhookDelivery, error) {
	began := time.Now()
	r := s.send(ctx, w, d, began)
	isTest := d.Reason == string(api.DeliveryForTest)
	if ctx.Err() != nil && r.status == 0 {
		if !isTest {
			return d, nil
		}
		r = result{problem: "interrupted"}
	}

	at, took := storage.FormatTime(began), time.Since(began).Milliseconds()
	d.Attempts++
	d.LastAttemptAt, d.DurationMs, d.NextAttemptAt = &at, &took, nil
	d.StatusCode, d.Error, d.ResponseBody = nil, r.problem, r.body
	if r.status != 0 {
		status := int64(r.status)
		d.StatusCode = &status
	}
	log := slog.With("webhookId", w.ID, "deliveryId", d.ID, "eventId", d.EventID, "type", d.EventType,
		"attempt", d.Attempts, "status", r.status) // and not the problem, which can quote the receiver
	switch {
	case r.problem == "":
		d.Status = string(api.DeliverySucceeded)
		log.Debug("webhook delivered")
	case r.retry && !isTest && d.Attempts <= w.RetryLimit:
		delay := max(events.RetryDelay(int(d.Attempts)), min(r.retryAfter, maxRetryAfter))
		next := storage.FormatTime(time.Now().Add(delay))
		d.NextAttemptAt = &next
		log.Warn("webhook not delivered, will retry", "in", delay.Round(time.Millisecond).String())
	default:
		d.Status = string(api.DeliveryFailed)
		log.Error("webhook not delivered")
	}

	// A result is worth keeping even if we are stopping.
	ctx = context.WithoutCancel(ctx)
	return d, s.store.Tx(ctx, func(q *storage.Queries) error {
		if err := q.SetDeliveryResult(ctx, db.SetDeliveryResultParams{
			ID: d.ID, Status: d.Status, Attempts: d.Attempts, NextAttemptAt: d.NextAttemptAt, LastAttemptAt: d.LastAttemptAt,
			DurationMs: d.DurationMs, StatusCode: d.StatusCode, Error: d.Error, ResponseBody: d.ResponseBody,
		}); err != nil {
			return err
		}
		return q.DeleteExtraDeliveries(ctx, db.DeleteExtraDeliveriesParams{WebhookID: w.ID, Keep: keepDeliveries})
	})
}

func (s *Sender) prune(ctx context.Context) {
	var n int64
	err := s.store.Tx(ctx, func(q *storage.Queries) (err error) {
		n, err = q.DeleteOldDeliveries(ctx, storage.FormatTime(time.Now().Add(-s.retention)))
		return err
	})
	if err != nil && ctx.Err() == nil {
		slog.Error("can't delete old webhook deliveries", "error", err)
	}
	if n > 0 {
		slog.Info("deleted old webhook deliveries", "count", n)
	}
}
