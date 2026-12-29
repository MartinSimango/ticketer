package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// TicketService manages tickets and their labels.
type TicketService struct {
	store *storage.Store
}

// NewTicketService builds a TicketService.
func NewTicketService(store *storage.Store) *TicketService {
	return &TicketService{store: store}
}

// TicketFilter picks tickets. Empty fields match everything.
type TicketFilter struct {
	Project string // key or id
	Status  string // column slug
	Label   string
	Query   string // text in the id, title, description or a label
}

// List returns the tickets that match every part of the filter.
func (s *TicketService) List(ctx context.Context, f TicketFilter) ([]api.Ticket, error) {
	var out []api.Ticket
	err := s.store.ReadTx(ctx, func(q *storage.Queries) error {
		projectID, err := optionalProject(ctx, q, f.Project)
		if err != nil {
			return err
		}
		rows, err := q.ListTickets(ctx, db.ListTicketsParams{
			ProjectID: projectID,
			Status:    optional(f.Status),
			Label:     optional(strings.TrimSpace(f.Label)),
			Q:         optional(f.Query),
		})
		if err != nil {
			return err
		}
		labelRows, err := q.ListAllTicketLabels(ctx, projectID)
		if err != nil {
			return err
		}
		labels := make(map[string][]string)
		for _, l := range labelRows {
			labels[l.TicketID] = append(labels[l.TicketID], l.Label)
		}
		out = make([]api.Ticket, len(rows))
		for i, r := range rows {
			out[i] = toTicket(r.Ticket, r.Status, labels[r.Ticket.ID])
		}
		return nil
	})
	return out, err
}

// Get returns one ticket.
func (s *TicketService) Get(ctx context.Context, id string) (*api.Ticket, error) {
	var out *api.Ticket
	err := s.store.ReadTx(ctx, func(q *storage.Queries) (err error) {
		_, out, err = getTicket(ctx, q, id)
		return err
	})
	return out, err
}

// Create adds a ticket at the end of its column.
func (s *TicketService) Create(ctx context.Context, in api.TicketCreate) (*api.Ticket, error) {
	t := db.Ticket{Title: strings.TrimSpace(in.Title), Type: string(api.Task), Priority: string(api.Medium)}
	var invalid []FieldError
	if strings.TrimSpace(in.Project) == "" {
		invalid = append(invalid, FieldError{"project", "project is required"})
	}
	invalid = append(invalid, applyFields(&t, &t.Title, in.Description, in.Type, in.Priority, in.Assignee)...)
	if len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}

	var out *api.Ticket
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, in.Project)
		if err != nil {
			return err
		}
		c, err := newTicketColumn(ctx, q, p.ID, in.Status)
		if err != nil {
			return err
		}
		if t.Number, err = q.NextTicketNumber(ctx, p.ID); err != nil {
			return err
		}
		if t.Position, err = q.NextPosition(ctx, c.ID); err != nil {
			return err
		}
		t.ID = TicketID(p.Key, t.Number)
		t.CreatedAt = storage.Now()
		if err := q.CreateTicket(ctx, db.CreateTicketParams{
			ID: t.ID, ProjectID: p.ID, Number: t.Number, ColumnID: c.ID,
			Title: t.Title, Description: t.Description, Type: t.Type, Priority: t.Priority, Assignee: t.Assignee,
			Position: t.Position, CreatedAt: t.CreatedAt, UpdatedAt: t.CreatedAt,
		}); err != nil {
			return err
		}
		if in.Labels != nil {
			if err := q.SetTicketLabels(ctx, t.ID, NormalizeLabels(*in.Labels)); err != nil {
				return err
			}
		}
		_, out, err = getTicket(ctx, q, t.ID)
		return err
	})
	return out, err
}

// Update changes the given fields. A new status puts the ticket at the end
// of that column.
func (s *TicketService) Update(ctx context.Context, id string, in api.TicketUpdate) (*api.Ticket, error) {
	var out *api.Ticket
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		row, before, err := getTicket(ctx, q, id)
		if err != nil {
			return err
		}
		t := row.Ticket
		if invalid := applyFields(&t, in.Title, in.Description, in.Type, in.Priority, in.Assignee); len(invalid) > 0 {
			return NewValidationError(invalid[0], invalid[1:]...)
		}
		if err := q.UpdateTicket(ctx, db.UpdateTicketParams{
			ID: t.ID, Title: t.Title, Description: t.Description, Type: t.Type,
			Priority: t.Priority, Assignee: t.Assignee, UpdatedAt: storage.Now(),
		}); err != nil {
			return err
		}
		if in.Labels != nil {
			if err := q.SetTicketLabels(ctx, t.ID, NormalizeLabels(*in.Labels)); err != nil {
				return err
			}
		}
		if in.Status != nil && *in.Status != before.Status {
			c, err := ticketColumn(ctx, q, t.ProjectID, *in.Status, "status")
			if err != nil {
				return err
			}
			if err := q.MoveTicket(ctx, t.ID, t.ColumnID, c.ID, -1); err != nil {
				return err
			}
		}
		_, out, err = getTicket(ctx, q, t.ID)
		return err
	})
	return out, err
}

// Move puts a ticket at a place in a column, or at its end without one.
func (s *TicketService) Move(ctx context.Context, id string, in api.TicketMove) (*api.Ticket, error) {
	index := -1
	if in.Position != nil {
		if index = *in.Position; index < 0 {
			return nil, NewValidationError(FieldError{"position", "position can't be negative"})
		}
	}
	var out *api.Ticket
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		row, _, err := getTicket(ctx, q, id)
		if err != nil {
			return err
		}
		t := row.Ticket
		c, err := ticketColumn(ctx, q, t.ProjectID, in.Status, "status")
		if err != nil {
			return err
		}
		if err := q.MoveTicket(ctx, t.ID, t.ColumnID, c.ID, index); err != nil {
			return err
		}
		if err := q.TouchTicket(ctx, db.TouchTicketParams{ID: t.ID, UpdatedAt: storage.Now()}); err != nil {
			return err
		}
		_, out, err = getTicket(ctx, q, t.ID)
		return err
	})
	return out, err
}

// Delete removes a ticket. Its id is never used again.
func (s *TicketService) Delete(ctx context.Context, id string) error {
	return s.store.Tx(ctx, func(q *storage.Queries) error {
		row, _, err := getTicket(ctx, q, id)
		if err != nil {
			return err
		}
		_, err = q.DeleteTicket(ctx, row.Ticket.ID)
		return err
	})
}

// Labels returns the labels in use with their ticket counts, most used first.
// project is a key or id, or "" for every project.
func (s *TicketService) Labels(ctx context.Context, project string) ([]api.LabelCount, error) {
	var out []api.LabelCount
	err := s.store.ReadTx(ctx, func(q *storage.Queries) error {
		projectID, err := optionalProject(ctx, q, project)
		if err != nil {
			return err
		}
		rows, err := q.CountLabels(ctx, projectID)
		if err != nil {
			return err
		}
		out = make([]api.LabelCount, len(rows))
		for i, r := range rows {
			out[i] = api.LabelCount{Label: r.Label, Count: int(r.Count)}
		}
		return nil
	})
	return out, err
}

// applyFields sets the given fields on t and returns what is wrong with them.
func applyFields(t *db.Ticket, title, description *string, typ *api.TicketType, priority *api.TicketPriority, assignee *string) []FieldError {
	var invalid []FieldError
	if title != nil {
		if t.Title = strings.TrimSpace(*title); t.Title == "" {
			invalid = append(invalid, FieldError{"title", "title is required"})
		}
	}
	if description != nil {
		t.Description = *description
	}
	if typ != nil {
		if t.Type = string(*typ); !ValidType(t.Type) {
			invalid = append(invalid, FieldError{"type", fmt.Sprintf("Invalid type: %q (use one of: story, task, bug, epic)", *typ)})
		}
	}
	if priority != nil {
		if t.Priority = string(*priority); !ValidPriority(t.Priority) {
			invalid = append(invalid, FieldError{"priority", fmt.Sprintf("Invalid priority: %q (use one of: low, medium, high, urgent)", *priority)})
		}
	}
	if assignee != nil {
		t.Assignee = strings.TrimSpace(*assignee)
	}
	return invalid
}

// ValidType reports whether s is a ticket type.
func ValidType(s string) bool {
	switch api.TicketType(s) {
	case api.Story, api.Task, api.Bug, api.Epic:
		return true
	}
	return false
}

// ValidPriority reports whether s is a ticket priority.
func ValidPriority(s string) bool {
	switch api.TicketPriority(s) {
	case api.Low, api.Medium, api.High, api.Urgent:
		return true
	}
	return false
}

// newTicketColumn is the column a new ticket goes in: the one asked for, else
// the backlog, else the project's first.
func newTicketColumn(ctx context.Context, q *storage.Queries, projectID string, status *string) (db.Column, error) {
	if status != nil {
		return ticketColumn(ctx, q, projectID, *status, "status")
	}
	c, err := q.GetColumn(ctx, db.GetColumnParams{ProjectID: projectID, Slug: "backlog"})
	if !storage.IsNotFound(err) {
		return c, err
	}
	cols, err := q.ListColumns(ctx, projectID)
	if err != nil {
		return c, err
	}
	return cols[0], nil // a project always has a column
}

func getTicket(ctx context.Context, q *storage.Queries, id string) (db.GetTicketRow, *api.Ticket, error) {
	row, err := q.GetTicket(ctx, strings.ToUpper(strings.TrimSpace(id)))
	if storage.IsNotFound(err) {
		return row, nil, NewError(CodeNotFound, "Ticket not found: "+id, err)
	}
	if err != nil {
		return row, nil, err
	}
	labels, err := q.ListTicketLabels(ctx, row.Ticket.ID)
	if err != nil {
		return row, nil, err
	}
	t := toTicket(row.Ticket, row.Status, labels)
	return row, &t, nil
}

// optionalProject resolves a project filter to an id, or nil for no filter.
func optionalProject(ctx context.Context, q *storage.Queries, ref string) (any, error) {
	if ref == "" {
		return nil, nil
	}
	p, err := getProject(ctx, q, ref)
	if err != nil {
		return nil, err
	}
	return p.ID, nil
}

// optional is s as a query argument, or NULL when empty.
func optional(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// TicketID builds a ticket's id, e.g. WEB-001.
func TicketID(key string, number int64) string { return fmt.Sprintf("%s-%03d", key, number) }

// NormalizeLabels trims labels, splits them at commas, and drops empty and
// repeated ones. Case is kept but doesn't make a label different.
func NormalizeLabels(labels []string) []string {
	seen := make(map[string]bool)
	out := []string{}
	for l := range strings.SplitSeq(strings.Join(labels, ","), ",") {
		l = strings.TrimSpace(l)
		if k := strings.ToLower(l); l != "" && !seen[k] {
			seen[k] = true
			out = append(out, l)
		}
	}
	return out
}

func toTicket(t db.Ticket, status string, labels []string) api.Ticket {
	if labels == nil {
		labels = []string{} // [] in JSON, not null
	}
	return api.Ticket{
		Id: t.ID, ProjectId: t.ProjectID, Title: t.Title, Description: t.Description,
		Type: api.TicketType(t.Type), Status: status, Priority: api.TicketPriority(t.Priority),
		Assignee: t.Assignee, Labels: labels, Position: int(t.Position),
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}
