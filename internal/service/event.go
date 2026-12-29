package service

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	defaultEventLimit = 100
	maxEventLimit     = 500
)

// EventService reads the event history. The other services write it.
type EventService struct {
	store *storage.Store
}

// NewEventService builds an EventService.
func NewEventService(store *storage.Store) *EventService {
	return &EventService{store: store}
}

// EventFilter picks events. Empty fields match everything.
type EventFilter struct {
	After    string // event id
	Type     api.EventType
	Project  string // key or id
	EntityID string
	Limit    *int // 100 if nil, at most 500
}

// List returns the events that match every part of the filter, oldest first.
func (s *EventService) List(ctx context.Context, f EventFilter) ([]api.Event, error) {
	var invalid []FieldError
	var after int64
	if f.After != "" {
		var err error
		if after, err = strconv.ParseInt(f.After, 10, 64); err != nil || after < 0 {
			invalid = append(invalid, FieldError{"after", fmt.Sprintf("Invalid after: %q (use an event's id)", f.After)})
		}
	}
	if f.Type != "" && !slices.Contains(events.Types, f.Type) {
		invalid = append(invalid, FieldError{"type", fmt.Sprintf("Invalid type: %q", f.Type)})
	}
	limit := defaultEventLimit
	if f.Limit != nil {
		limit = *f.Limit
	}
	if limit < 1 || limit > maxEventLimit {
		invalid = append(invalid, FieldError{"limit", fmt.Sprintf("limit must be between 1 and %d", maxEventLimit)})
	}
	if len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}

	var rows []db.Event
	err := s.store.ReadTx(ctx, func(q *storage.Queries) error {
		project, err := eventProject(ctx, q, f.Project)
		if err != nil {
			return err
		}
		rows, err = q.ListEvents(ctx, db.ListEventsParams{
			After: after, Type: optional(string(f.Type)), Project: optional(project),
			EntityID: optional(strings.TrimSpace(f.EntityID)), Max: int64(limit),
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]api.Event, len(rows))
	for i, row := range rows {
		if out[i], err = events.FromRow(row); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// eventProject returns the key that events have for a project's key or id. The
// project may have been deleted, so an unknown one is taken for its key.
func eventProject(ctx context.Context, q *storage.Queries, ref string) (string, error) {
	ref = strings.ToUpper(strings.TrimSpace(ref))
	if ref == "" {
		return "", nil
	}
	p, err := q.GetProject(ctx, ref)
	if storage.IsNotFound(err) {
		return ref, nil
	}
	return p.Key, err
}
