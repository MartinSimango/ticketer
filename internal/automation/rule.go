// Package automation runs rules: when something happens, and some conditions
// hold, do this. The rules come from the scripts in automations/, which
// luaapi reads.
//
// An event can come more than once, and an action can fail. So what each rule
// did about an event is in the database, which is also the history that the user
// sees.
//
// docs/automations.md describes it to those who write rules.
package automation

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// Rule says what to do when something happens.
type Rule struct {
	Name string // unique in its file
	On   api.EventType
	// Match and When are the conditions. When may be nil. again says that it
	// failed before with the same event.
	Match Match
	When  func(ctx context.Context, e api.Event, again bool) (bool, error)
	// Action is the name of what Run does.
	Action string
	// Status is the column that the action puts the ticket in, if any.
	Status string
	// Run runs the action, and returns its result, to be stored as JSON. An
	// error is for the user, and may hold ticket contents. It means to try again
	// later, unless it is events.Permanent. ctx has the origin of the event.
	Run func(ctx context.Context, e api.Event, again bool) (any, error)
}

// holds reports whether the event meets the conditions.
func (r Rule) holds(ctx context.Context, e api.Event, again bool) (bool, error) {
	if ok, err := r.Match.matches(e); err != nil || !ok || r.When == nil {
		return ok, err
	}
	return r.When(ctx, e, again)
}

// Match is a condition on what is in an event. Of each field, one value has to
// fit. An empty field fits everything.
type Match struct {
	Project []string // keys, in any case
	// From and To are the columns of a ticket.moved event. With either, moves
	// inside a column don't match.
	From, To []string
	// These are about the ticket of a ticket.* event, as it was after the change.
	Type, Priority, Effort []string
	Label                  []string // in any case
}

func (m Match) matches(e api.Event) (bool, error) {
	if len(m.Project) > 0 && (e.Project == nil || !containsFold(m.Project, *e.Project)) {
		return false, nil
	}
	if len(m.From)+len(m.To) > 0 {
		move, err := e.Data.AsTicketMovedData()
		if err != nil || move.From == move.To || !fits(m.From, move.From) || !fits(m.To, move.To) {
			return false, err
		}
	}
	if len(m.Type)+len(m.Priority)+len(m.Effort)+len(m.Label) == 0 {
		return true, nil
	}
	ticket, err := Ticket(e)
	effort := cmp.Or(ticket.Effort, api.EffortNone) // events from before 0.8.0 have none
	return err == nil && fits(m.Type, string(ticket.Type)) && fits(m.Priority, string(ticket.Priority)) && fits(m.Effort, string(effort)) &&
		(len(m.Label) == 0 || slices.ContainsFunc(ticket.Labels, func(l string) bool { return containsFold(m.Label, l) })), err
}

func fits(values []string, value string) bool {
	return len(values) == 0 || slices.Contains(values, value)
}

func containsFold(values []string, value string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return strings.EqualFold(v, value) })
}

// Ticket returns the ticket in a ticket.* event.
func Ticket(e api.Event) (api.Ticket, error) {
	data, err := e.Data.AsTicketEventData() // the others have this field too
	return data.Ticket, err
}
