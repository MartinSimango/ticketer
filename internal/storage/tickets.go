package storage

import (
	"context"
	"slices"

	"github.com/MartinSimango/ticketer/internal/db"
)

// SetTicketLabels replaces a ticket's labels, keeping their order.
func (q *Queries) SetTicketLabels(ctx context.Context, ticketID string, labels []string) error {
	if err := q.DeleteTicketLabels(ctx, ticketID); err != nil {
		return err
	}
	for i, l := range labels {
		if err := q.AddTicketLabel(ctx, db.AddTicketLabelParams{TicketID: ticketID, Label: l, Position: int64(i)}); err != nil {
			return err
		}
	}
	return nil
}

// MoveTicket puts a ticket at index in column to, or at its end if index is
// negative or too high. It renumbers both columns from 0 without gaps. It
// returns the ticket's old place in its column, counted from 0, and whether it
// moved; if not, nothing is written.
func (q *Queries) MoveTicket(ctx context.Context, ticketID string, from, to int64, index int) (old int, moved bool, err error) {
	isTicket := func(r db.ListColumnOrderRow) bool { return r.ID == ticketID }
	rest, err := q.ListColumnOrder(ctx, from)
	if err != nil {
		return 0, false, err
	}
	old = slices.IndexFunc(rest, isTicket)
	rest = slices.DeleteFunc(rest, isTicket)
	order := rest
	if from != to {
		if order, err = q.ListColumnOrder(ctx, to); err != nil {
			return 0, false, err
		}
	}
	if index < 0 || index > len(order) {
		index = len(order)
	}
	if from == to && index == old {
		return old, false, nil
	}
	// Position -1 makes sure the ticket itself is written.
	order = slices.Insert(order, index, db.ListColumnOrderRow{ID: ticketID, Position: -1})
	if err := q.renumber(ctx, to, order); err != nil {
		return 0, false, err
	}
	if from != to {
		if err := q.renumber(ctx, from, rest); err != nil {
			return 0, false, err
		}
	}
	return old, true, nil
}

// MoveAllTickets puts every ticket of column from at the end of column to.
func (q *Queries) MoveAllTickets(ctx context.Context, from, to int64) error {
	order, err := q.ListColumnOrder(ctx, to)
	if err != nil {
		return err
	}
	moved, err := q.ListColumnOrder(ctx, from)
	if err != nil {
		return err
	}
	for i := range moved {
		moved[i].Position = -1
	}
	return q.renumber(ctx, to, append(order, moved...))
}

func (q *Queries) renumber(ctx context.Context, column int64, order []db.ListColumnOrderRow) error {
	for i, t := range order {
		if t.Position == int64(i) {
			continue
		}
		if err := q.PlaceTicket(ctx, db.PlaceTicketParams{ColumnID: column, Position: int64(i), ID: t.ID}); err != nil {
			return err
		}
	}
	return nil
}
