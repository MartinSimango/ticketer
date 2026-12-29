package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	// pollInterval is how often to look for work without being woken: for
	// events added by another process, and after a database error.
	pollInterval = time.Minute
	// pruneInterval is how often old events are deleted.
	pruneInterval = time.Hour
	// stopTimeout is how long consumers get to finish after Stop or Remove. It
	// matches the server's, and runs at the same time.
	stopTimeout = 5 * time.Second

	// The attempts at an event are spread over about three hours.
	maxAttempts = 10
	firstDelay  = time.Second
	maxDelay    = time.Hour
)

// Consumer handles every event at least once, also those from while the
// daemon was down.
//
// It gets one event at a time, in order. An event it fails to handle is
// retried later, and the ones after it go ahead meanwhile. So after a failure,
// an older event of a ticket can arrive after a newer one: compare ids where
// that matters.
type Consumer interface {
	// Name identifies the consumer across restarts. A name not seen before
	// starts with the next event, not with old ones.
	Name() string
	// Handle handles an event. An error means to try again later, unless it
	// is Permanent. Errors are logged and stored, so they must not contain
	// event data. Handle must return soon after ctx is done.
	Handle(ctx context.Context, e api.Event) error
}

// Dispatcher delivers events to consumers and subscribers.
type Dispatcher struct {
	store     *storage.Store
	retention time.Duration
	hub       hub
	onPrune   []func(ctx context.Context, before string)

	// changing is held while consumers are registered and old events deleted,
	// so a consumer's place is never passed by a deletion.
	changing sync.Mutex
	// mu guards the rest. It is held only briefly: each commit needs it.
	mu      sync.Mutex
	workers []*worker
	running sync.WaitGroup
	ctx     context.Context // nil before Start

	cancel  context.CancelFunc
	stopped chan struct{}
}

// NewDispatcher builds a Dispatcher. Events older than retention are deleted
// once every consumer is done with them.
func NewDispatcher(store *storage.Store, retention time.Duration, consumers ...Consumer) *Dispatcher {
	d := &Dispatcher{store: store, retention: retention, hub: newHub(store)}
	for _, c := range consumers {
		d.workers = append(d.workers, newWorker(store, c))
	}
	return d
}

// OnPrune has fn called whenever old events are deleted, with the time before
// which things are too old to keep. Use it before Start.
func (d *Dispatcher) OnPrune(fn func(ctx context.Context, before string)) {
	d.onPrune = append(d.onPrune, fn)
}

// Start registers the consumers and starts delivering, until Stop is called or
// ctx is done.
func (d *Dispatcher) Start(ctx context.Context) error {
	d.changing.Lock()
	defer d.changing.Unlock()
	workers := d.list()
	if err := d.store.Tx(ctx, func(q *storage.Queries) error {
		for _, w := range workers {
			if err := q.AddEventConsumer(ctx, w.consumer.Name()); err != nil {
				return err
			}
		}
		var err error
		d.hub.last, err = q.LastEventID(ctx)
		return err
	}); err != nil {
		return fmt.Errorf("registering event consumers: %w", err)
	}

	ctx, d.cancel = context.WithCancel(ctx)
	d.stopped = make(chan struct{})
	d.store.OnEvents(d.wakeAll)

	d.mu.Lock()
	d.ctx = ctx
	for _, w := range workers {
		d.run(w)
	}
	d.running.Go(func() { d.hub.run(ctx) })
	d.running.Go(func() { d.prune(ctx) })
	d.mu.Unlock()
	go func() {
		defer close(d.stopped)
		<-ctx.Done()
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			d.mu.Lock() // whoever holds it may be starting one more
			d.mu.Unlock()
			d.running.Wait()
		}()
		select {
		case <-finished:
		case <-time.After(stopTimeout):
			slog.Warn("event consumers didn't stop in time; their events will be delivered again")
		}
	}()
	return nil
}

// run starts a worker. d.mu must be held, and d.ctx set.
func (d *Dispatcher) run(w *worker) {
	var ctx context.Context
	ctx, w.cancel = context.WithCancel(d.ctx)
	d.running.Go(func() {
		defer close(w.stopped)
		defer w.cancel()
		w.run(ctx)
	})
}

// list returns the workers there are now.
func (d *Dispatcher) list() []*worker {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.workers)
}

// Add adds a consumer, which gets the events after the last one it was done
// with. Old events are kept for it until it is removed.
func (d *Dispatcher) Add(ctx context.Context, c Consumer) error {
	d.changing.Lock()
	defer d.changing.Unlock()
	if slices.ContainsFunc(d.list(), func(w *worker) bool { return w.consumer.Name() == c.Name() }) {
		return fmt.Errorf("there is already an event consumer %q", c.Name())
	}
	if err := d.store.Tx(ctx, func(q *storage.Queries) error { return q.AddEventConsumer(ctx, c.Name()) }); err != nil {
		return fmt.Errorf("registering the event consumer %q: %w", c.Name(), err)
	}
	w := newWorker(d.store, c)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx != nil {
		if d.ctx.Err() != nil {
			return errors.New("the event dispatcher has stopped")
		}
		d.run(w)
	}
	d.workers = append(d.workers, w)
	return nil
}

// Remove removes the consumer with this name, if there is one. It ends the
// context of a delivery in progress and waits for it, but not for long; that
// event is delivered again if the consumer comes back. A consumer must not
// remove itself while it handles an event.
func (d *Dispatcher) Remove(name string) {
	d.mu.Lock()
	i := slices.IndexFunc(d.workers, func(w *worker) bool { return w.consumer.Name() == name })
	if i < 0 {
		d.mu.Unlock()
		return
	}
	w := d.workers[i]
	started := w.cancel != nil
	d.mu.Unlock()
	if started {
		w.cancel()
		select {
		case <-w.stopped:
		case <-time.After(stopTimeout):
			slog.Warn("an event consumer didn't stop in time", "consumer", name)
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.workers = slices.DeleteFunc(d.workers, func(other *worker) bool { return other == w })
}

// Forget makes a consumer that isn't there any more lose its place in the event
// log: nothing is retried, and if it is added again, it starts with the next
// event.
func (d *Dispatcher) Forget(ctx context.Context, name string) error {
	d.changing.Lock()
	defer d.changing.Unlock()
	if slices.ContainsFunc(d.list(), func(w *worker) bool { return w.consumer.Name() == name }) {
		return fmt.Errorf("the event consumer %q is still there", name)
	}
	if err := d.store.Tx(ctx, func(q *storage.Queries) error { return q.DeleteEventConsumer(ctx, name) }); err != nil {
		return fmt.Errorf("removing the event consumer %q: %w", name, err)
	}
	return nil
}

// Stop stops delivering and waits for the consumers to finish, but not for
// long. What is left is delivered after the next Start.
func (d *Dispatcher) Stop() {
	d.cancel()
	<-d.stopped
}

func (d *Dispatcher) wakeAll() {
	for _, w := range d.list() {
		signal(w.wake)
	}
	signal(d.hub.wake)
}

// signal wakes the reader of c, unless a wake-up is already waiting for it.
func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// pause waits for a signal, at most for timeout. It reports false when ctx is
// done.
func pause(ctx context.Context, wake <-chan struct{}, timeout time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-wake:
	case <-time.After(timeout):
	}
	return true
}

// prune deletes old events now and then.
func (d *Dispatcher) prune(ctx context.Context) {
	for {
		n, err := d.deleteOldEvents(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("can't delete old events", "error", err)
		}
		if n > 0 {
			slog.Info("deleted old events", "count", n)
		}
		for _, fn := range d.onPrune {
			fn(ctx, d.tooOld())
		}
		if !pause(ctx, nil, pruneInterval) {
			return
		}
	}
}

// deleteOldEvents only considers the consumers this dispatcher has. One that
// is gone for good must not keep events forever. The newest event always
// stays: its id tells clients of the event stream if they missed anything.
func (d *Dispatcher) deleteOldEvents(ctx context.Context) (deleted int64, err error) {
	d.changing.Lock()
	defer d.changing.Unlock()
	workers := d.list()
	err = d.store.Tx(ctx, func(q *storage.Queries) error {
		before, err := q.LastEventID(ctx)
		if err != nil {
			return err
		}
		for _, w := range workers {
			first, err := q.FirstUnfinishedEvent(ctx, w.consumer.Name())
			if err != nil {
				return err
			}
			before = min(before, first)
		}
		deleted, err = q.DeleteOldEvents(ctx, db.DeleteOldEventsParams{
			Before: before, Since: d.tooOld(),
		})
		return err
	})
	return deleted, err
}

func (d *Dispatcher) tooOld() string { return storage.FormatTime(time.Now().Add(-d.retention)) }

// worker delivers events to one consumer. Each consumer has its own, so a slow
// one holds up nobody else.
type worker struct {
	store    *storage.Store
	consumer Consumer
	wake     chan struct{}

	cancel  context.CancelFunc // nil until it runs
	stopped chan struct{}      // closed when it no longer runs
}

func newWorker(store *storage.Store, c Consumer) *worker {
	return &worker{store: store, consumer: c, wake: make(chan struct{}, 1), stopped: make(chan struct{})}
}

func (w *worker) run(ctx context.Context) {
	for {
		wait, err := w.step(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Error("can't deliver events", "consumer", w.consumer.Name(), "error", err)
			wait = pollInterval
		}
		if wait > 0 && !pause(ctx, w.wake, wait) {
			return
		}
	}
}

// step delivers one event, or returns how long to wait for one.
func (w *worker) step(ctx context.Context) (wait time.Duration, err error) {
	row, attempt, wait, err := w.next(ctx)
	if err != nil || wait > 0 {
		return wait, err
	}
	failure := w.handle(context.WithValue(ctx, lastAttemptKey{}, attempt >= maxAttempts), row)
	if failure != nil && ctx.Err() != nil {
		return 0, nil // stopping isn't the event's fault: try it again after the next start
	}
	// A result is worth keeping even if we are stopping.
	return 0, w.settle(context.WithoutCancel(ctx), row, attempt, failure)
}

type lastAttemptKey struct{}

// LastAttempt reports, from the context given to Consumer.Handle, whether the
// event won't come again even if handling it fails.
func LastAttempt(ctx context.Context) bool {
	last, _ := ctx.Value(lastAttemptKey{}).(bool)
	return last
}

// next finds the event to deliver, and which attempt it is. New events go
// before retries, so failing ones hold up nothing.
func (w *worker) next(ctx context.Context) (row db.Event, attempt int, wait time.Duration, err error) {
	row, err = w.store.NextEvent(ctx, w.consumer.Name())
	if !storage.IsNotFound(err) {
		return row, 1, 0, err
	}
	retry, err := w.store.NextRetry(ctx, w.consumer.Name())
	if storage.IsNotFound(err) {
		return row, 0, pollInterval, nil
	}
	if err != nil {
		return row, 0, 0, err
	}
	due, err := time.Parse(time.RFC3339, retry.NextAttemptAt)
	if err != nil {
		return row, 0, 0, err
	}
	if wait := time.Until(due); wait > 0 {
		return row, 0, min(wait, pollInterval), nil
	}
	return retry.Event, int(retry.Attempts) + 1, 0, nil
}

// handle calls the consumer. A panic counts as an error.
func (w *worker) handle(ctx context.Context, row db.Event) (err error) {
	defer func() {
		if v := recover(); v != nil {
			// The value may contain event data, so only its type is logged.
			err = fmt.Errorf("panic: %T", v)
			slog.Error("event consumer panicked", "consumer", w.consumer.Name(), "eventId", row.ID,
				"error", err, "stack", string(debug.Stack()))
		}
	}()
	e, err := FromRow(row)
	if err != nil {
		return Permanent(err)
	}
	return w.consumer.Handle(ctx, e)
}

// settle stores the result of an attempt.
func (w *worker) settle(ctx context.Context, row db.Event, attempt int, failure error) error {
	name := w.consumer.Name()
	return w.store.Tx(ctx, func(q *storage.Queries) error {
		if err := q.AdvanceEventConsumer(ctx, db.AdvanceEventConsumerParams{Name: name, EventID: row.ID}); err != nil {
			return err
		}
		if failure == nil {
			return q.DeleteEventFailure(ctx, db.DeleteEventFailureParams{EventID: row.ID, Consumer: name})
		}
		log := slog.With("consumer", name, "eventId", row.ID, "type", row.Type, "attempt", attempt, "error", failure)
		var next *string
		if attempt < maxAttempts && !IsPermanent(failure) {
			delay := RetryDelay(attempt)
			at := storage.FormatTime(time.Now().Add(delay))
			next = &at
			log.Warn("event not handled, will retry", "in", delay.Round(time.Millisecond).String())
		} else {
			log.Error("event not handled, giving up")
		}
		return q.SetEventFailure(ctx, db.SetEventFailureParams{
			EventID: row.ID, Consumer: name, Attempts: int64(attempt), NextAttemptAt: next, LastError: failure.Error(),
		})
	})
}

// RetryDelay is how long to wait after a failed attempt, counted from 1: about
// 1s, 4s, 16s and so on up to an hour. The random part keeps events that
// failed together from being retried together.
func RetryDelay(attempt int) time.Duration {
	delay := firstDelay
	for range attempt - 1 {
		delay = min(delay*4, maxDelay)
	}
	return delay/2 + rand.N(delay/2)
}
