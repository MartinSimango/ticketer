package service

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	// MaxEventStreams is how many streams can be open at once.
	MaxEventStreams = 100
	// maxMissed is how many events a client may catch up on. Past that,
	// reading the current state again is less work for both sides.
	maxMissed = 1000
	// streamBuffer is how many events a client can be behind while it reads.
	// Deleting a column makes one for each of its tickets at once.
	streamBuffer = 512
	streamPage   = 100
)

// EventStreamService lets clients follow the events as they happen.
type EventStreamService struct {
	store      *storage.Store
	dispatcher *events.Dispatcher
	slots      chan struct{}
}

// NewEventStreamService builds an EventStreamService.
func NewEventStreamService(store *storage.Store, dispatcher *events.Dispatcher) *EventStreamService {
	return &EventStreamService{store: store, dispatcher: dispatcher, slots: make(chan struct{}, MaxEventStreams)}
}

// EventStream is one client's place in the events. It is not safe for
// concurrent use.
type EventStream struct {
	store   *storage.Store
	sub     *events.Subscription
	slots   chan struct{}
	project string // key; empty for all projects
	last    int64  // the last event returned or known to be of no interest

	reset    bool
	missed   []db.Event // read from the database, not returned yet
	caughtUp bool       // the database has no more; the rest comes from sub
}

// Open starts a stream of the events after the one with id after, optionally
// of one project. Close it when done.
func (s *EventStreamService) Open(ctx context.Context, after, project string) (*EventStream, error) {
	select {
	case s.slots <- struct{}{}:
	default:
		return nil, NewError(CodeUnavailable, fmt.Sprintf("%d event streams are open, which is the most there can be", MaxEventStreams), nil)
	}
	// Subscribe before looking at the database, so that no event falls
	// between the two. Those in both are skipped by their ids.
	st := &EventStream{store: s.store, sub: s.dispatcher.Subscribe(streamBuffer), slots: s.slots}
	if err := st.start(ctx, after, project); err != nil {
		st.Close()
		return nil, err
	}
	return st, nil
}

func (st *EventStream) start(ctx context.Context, after, project string) error {
	return st.store.ReadTx(ctx, func(q *storage.Queries) error {
		var err error
		if st.project, err = eventProject(ctx, q, project); err != nil {
			return err
		}
		newest, err := q.LastEventID(ctx)
		if err != nil {
			return err
		}
		last, err := strconv.ParseInt(after, 10, 64)
		if err == nil && last >= 0 && last <= newest && newest-last <= maxMissed {
			// Ids have no gaps, so the events after the client's are all
			// there if the next one is.
			next, err := q.ListEvents(ctx, db.ListEventsParams{After: last, Max: 1})
			if err != nil {
				return err
			}
			if last == newest || len(next) > 0 && next[0].ID == last+1 {
				st.last = last
				return nil
			}
		}
		st.last, st.reset, st.caughtUp = newest, true, true
		return nil
	})
}

// Reset reports whether the client must read everything again, because the
// stream can't go on from where the client was. The stream then starts after
// the event with id last.
func (st *EventStream) Reset() (last string, reset bool) {
	return strconv.FormatInt(st.last, 10), st.reset
}

// Next waits for the next event. It returns io.EOF when the stream has ended:
// the daemon is stopping, or the client has fallen too far behind. After any
// other error, such as a timeout of ctx, it can be called again.
func (st *EventStream) Next(ctx context.Context) (e api.Event, err error) {
	if !st.caughtUp && len(st.missed) == 0 {
		st.missed, err = st.store.ListEvents(ctx, db.ListEventsParams{
			After: st.last, Project: optional(st.project), Max: streamPage,
		})
		if err != nil {
			return e, err
		}
		st.caughtUp = len(st.missed) < streamPage
	}
	if len(st.missed) > 0 {
		row := st.missed[0]
		st.missed = st.missed[1:]
		st.last = row.ID
		return events.FromRow(row)
	}
	for {
		select {
		case <-ctx.Done():
			return e, ctx.Err()
		case e, open := <-st.sub.C:
			if !open {
				return e, io.EOF
			}
			id, err := strconv.ParseInt(e.Id, 10, 64)
			if err != nil {
				return e, err
			}
			if id <= st.last || st.project != "" && (e.Project == nil || *e.Project != st.project) {
				continue
			}
			st.last = id
			return e, nil
		}
	}
}

// Close ends the stream.
func (st *EventStream) Close() {
	st.sub.Close()
	<-st.slots
}
