// Package events records what changed and delivers it. Services record events
// in the transaction of the change; the Dispatcher hands them to consumers,
// at least once each, and to subscribers, as they come.
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// version is the version of the shape of every event's data.
const version = 1

// Types lists every event type.
var Types = []api.EventType{
	api.TicketCreated, api.TicketUpdated, api.TicketMoved, api.TicketDeleted,
	api.ProjectCreated, api.ProjectUpdated, api.ProjectDeleted,
	api.ColumnCreated, api.ColumnUpdated, api.ColumnReordered, api.ColumnDeleted,
	api.AgentStarted, api.AgentFailed, api.AgentChanged, api.AgentEnded,
	api.QuestionsAsked, api.QuestionsAnswered, api.SpecProposed, api.SpecApproved,
}

// MaxDepth is how long a chain of reactions to a change can get: a reaction to
// it, a reaction to that, and so on. A plugin that reacts to its own changes, or several
// that react to each other's, would otherwise go on forever.
const MaxDepth = 5

// ErrTooDeep means that a change was refused because of MaxDepth.
var ErrTooDeep = fmt.Errorf("the change was refused: it is number %d in a chain of changes that plugins made in reaction to their own or each other's, and %d is the most", MaxDepth+1, MaxDepth)

// Record adds an event to the transaction of q. project is a key, and data is
// the api type the spec names for the event type. It fails with ErrTooDeep if
// the change is one reaction too many, and so must the transaction.
func Record(ctx context.Context, q *storage.Queries, typ api.EventType, project, entityID string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("encoding a %s event: %w", typ, err)
	}
	if err := CheckDepth(ctx); err != nil {
		return err
	}
	c := causeFrom(ctx)
	return q.AddEvent(ctx, db.InsertEventParams{
		Type: string(typ), Project: &project, EntityID: entityID, Version: version,
		Origin: c.origin, Depth: int64(c.depth), CreatedAt: storage.Now(), Data: string(b),
	})
}

// CheckDepth returns ErrTooDeep if Record would. It is for what can't be undone
// when Record fails.
func CheckDepth(ctx context.Context) error {
	if causeFrom(ctx).depth > MaxDepth {
		return ErrTooDeep
	}
	return nil
}

// FromRow is a stored event as the API shows it.
func FromRow(row db.Event) (api.Event, error) {
	e := api.Event{
		Id: strconv.FormatInt(row.ID, 10), Type: api.EventType(row.Type), Timestamp: row.CreatedAt,
		Project: row.Project, EntityId: row.EntityID, Version: int(row.Version),
		Origin: row.Origin, Depth: int(row.Depth),
	}
	if err := e.Data.UnmarshalJSON([]byte(row.Data)); err != nil {
		return e, fmt.Errorf("decoding event %d: %w", row.ID, err)
	}
	return e, nil
}

// The origins of changes by people and agents.
const (
	OriginAPI = "api" // over HTTP
	OriginMCP = "mcp"
	// OriginScript is a script that was run once, by `ticketer run`.
	OriginScript = "script"
)

type cause struct {
	origin string
	depth  int
}

type causeKey struct{}

// WithOrigin makes the events recorded with the returned context name origin,
// such as "plugin:triage", as who caused them. depth is 0 for a change by a
// person or agent, and one more than that of the change it reacts to for any
// other. Without it, events have origin "api" and depth 0.
func WithOrigin(ctx context.Context, origin string, depth int) context.Context {
	return context.WithValue(ctx, causeKey{}, cause{origin, depth})
}

// Reacting is WithOrigin for whoever reacts to what ctx stands for: the depth
// is one more than that of ctx.
func Reacting(ctx context.Context, origin string) context.Context {
	return WithOrigin(ctx, origin, causeFrom(ctx).depth+1)
}

// Origin is who events recorded with ctx say caused them.
func Origin(ctx context.Context) string { return causeFrom(ctx).origin }

func causeFrom(ctx context.Context) cause {
	if c, ok := ctx.Value(causeKey{}).(cause); ok {
		return c
	}
	return cause{origin: OriginAPI}
}

// permanentError is an error that a retry won't fix.
type permanentError struct{ error }

func (e permanentError) Unwrap() error { return e.error }

// Permanent marks a Consumer's error as one that a retry won't fix.
func Permanent(err error) error { return permanentError{err} }

// IsPermanent reports whether an error is marked with Permanent.
func IsPermanent(err error) bool {
	var p permanentError
	return errors.As(err, &p)
}
