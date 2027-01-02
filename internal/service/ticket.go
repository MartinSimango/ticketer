package service

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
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
			out[i] = toTicket(r.Ticket, r.Status, r.Source, r.Refined, labels[r.Ticket.ID])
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
	t := db.Ticket{Title: strings.TrimSpace(in.Title), Type: string(api.Task), Priority: string(api.Medium), Effort: string(api.EffortNone)}
	var invalid []FieldError
	if strings.TrimSpace(in.Project) == "" {
		invalid = append(invalid, FieldError{"project", "project is required"})
	}
	invalid = append(invalid, applyFields(&t, &t.Title, in.Description, in.Type, in.Priority, in.Effort, in.Assignee)...)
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
		if t.SourceID, err = ticketSource(ctx, q, p.ID, deref(in.Source)); err != nil {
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
			Title: t.Title, Description: t.Description, Type: t.Type, Priority: t.Priority, Effort: t.Effort, SourceID: t.SourceID, Assignee: t.Assignee,
			Position: t.Position, CreatedAt: t.CreatedAt, UpdatedAt: t.CreatedAt,
		}); err != nil {
			return err
		}
		if in.Labels != nil {
			if err := q.SetTicketLabels(ctx, t.ID, NormalizeLabels(*in.Labels)); err != nil {
				return err
			}
		}
		if _, out, err = getTicket(ctx, q, t.ID); err != nil {
			return err
		}
		return events.Record(ctx, q, api.TicketCreated, p.Key, t.ID, api.TicketEventData{Ticket: *out})
	})
	return out, err
}

// Update changes the given fields. A new status puts the ticket at the end
// of that column. The fields and the status each get their own event.
func (s *TicketService) Update(ctx context.Context, id string, in api.TicketUpdate) (*api.Ticket, error) {
	var out *api.Ticket
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		row, before, err := getTicket(ctx, q, id)
		if err != nil {
			return err
		}
		p, err := q.GetProject(ctx, row.Ticket.ProjectID)
		if err != nil {
			return err
		}
		if out, err = updateFields(ctx, q, p.Key, row.Ticket, before, in); err != nil {
			return err
		}
		if in.Status != nil && *in.Status != before.Status {
			out, err = moveTicket(ctx, q, p.Key, row, out, *in.Status, -1)
		}
		return err
	})
	return out, err
}

// updateFields changes everything in but the status, and records it. If
// nothing changes it returns before.
func updateFields(ctx context.Context, q *storage.Queries, project string, t db.Ticket, before *api.Ticket, in api.TicketUpdate) (*api.Ticket, error) {
	if invalid := applyFields(&t, in.Title, in.Description, in.Type, in.Priority, in.Effort, in.Assignee); len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}
	previous := api.TicketPrevious{
		Title:       ifChanged(before.Title, t.Title),
		Description: ifChanged(before.Description, t.Description),
		Type:        ifChanged(before.Type, api.TicketType(t.Type)),
		Priority:    ifChanged(before.Priority, api.TicketPriority(t.Priority)),
		Effort:      ifChanged(before.Effort, api.TicketEffort(t.Effort)),
		Assignee:    ifChanged(before.Assignee, t.Assignee),
	}
	if in.Source != nil && *in.Source != before.Source {
		var err error
		if t.SourceID, err = ticketSource(ctx, q, t.ProjectID, *in.Source); err != nil {
			return nil, err
		}
		previous.Source = &before.Source
	}
	if in.Labels != nil {
		if labels := NormalizeLabels(*in.Labels); !slices.Equal(labels, before.Labels) {
			previous.Labels = &before.Labels
			if err := q.SetTicketLabels(ctx, t.ID, labels); err != nil {
				return nil, err
			}
		}
	}
	if previous == (api.TicketPrevious{}) {
		return before, nil
	}
	if err := q.UpdateTicket(ctx, db.UpdateTicketParams{
		ID: t.ID, Title: t.Title, Description: t.Description, Type: t.Type,
		Priority: t.Priority, Effort: t.Effort, SourceID: t.SourceID, Assignee: t.Assignee, UpdatedAt: storage.Now(),
	}); err != nil {
		return nil, err
	}
	_, out, err := getTicket(ctx, q, t.ID)
	if err != nil {
		return nil, err
	}
	return out, events.Record(ctx, q, api.TicketUpdated, project, t.ID, api.TicketUpdatedData{Ticket: *out, Previous: previous})
}

// ifChanged is the old value of a field that changed, or nil.
func ifChanged[T comparable](before, after T) *T {
	if before == after {
		return nil
	}
	return &before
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
		row, before, err := getTicket(ctx, q, id)
		if err != nil {
			return err
		}
		p, err := q.GetProject(ctx, row.Ticket.ProjectID)
		if err != nil {
			return err
		}
		out, err = moveTicket(ctx, q, p.Key, row, before, in.Status, index)
		return err
	})
	return out, err
}

// moveTicket puts a ticket at index in the column status, or at its end if
// index is negative or too high. If that is where it is, it returns before.
func moveTicket(ctx context.Context, q *storage.Queries, project string, row db.GetTicketRow, before *api.Ticket, status string, index int) (*api.Ticket, error) {
	c, err := ticketColumn(ctx, q, row.Ticket.ProjectID, status, "status")
	if err != nil {
		return nil, err
	}
	from, moved, err := q.MoveTicket(ctx, row.Ticket.ID, row.Ticket.ColumnID, c.ID, index)
	if err != nil {
		return nil, err
	}
	if !moved {
		return before, nil
	}
	return ticketMoved(ctx, q, project, row.Ticket.ID, row.Status, from)
}

// ticketMoved marks a ticket that has just moved as updated, and records the
// move. It returns the ticket as it is now.
func ticketMoved(ctx context.Context, q *storage.Queries, project, id, from string, fromPosition int) (*api.Ticket, error) {
	if err := q.TouchTicket(ctx, db.TouchTicketParams{ID: id, UpdatedAt: storage.Now()}); err != nil {
		return nil, err
	}
	_, t, err := getTicket(ctx, q, id)
	if err != nil {
		return nil, err
	}
	return t, events.Record(ctx, q, api.TicketMoved, project, id, api.TicketMovedData{
		Ticket: *t, From: from, To: t.Status, FromPosition: fromPosition, ToPosition: t.Position,
	})
}

// Delete removes a ticket. Its id is never used again.
func (s *TicketService) Delete(ctx context.Context, id string) error {
	return s.store.Tx(ctx, func(q *storage.Queries) error {
		row, last, err := getTicket(ctx, q, id)
		if err != nil {
			return err
		}
		p, err := q.GetProject(ctx, row.Ticket.ProjectID)
		if err != nil {
			return err
		}
		if _, err := q.DeleteTicket(ctx, row.Ticket.ID); err != nil {
			return err
		}
		return events.Record(ctx, q, api.TicketDeleted, p.Key, last.Id, api.TicketEventData{Ticket: *last})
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
func applyFields(t *db.Ticket, title, description *string, typ *api.TicketType, priority *api.TicketPriority, effort *api.TicketEffort, assignee *string) []FieldError {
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
	if effort != nil {
		if t.Effort = string(*effort); !ValidEffort(t.Effort) {
			invalid = append(invalid, FieldError{"effort", fmt.Sprintf("Invalid effort: %q (use one of: none, low, medium, high)", *effort)})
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

// ValidEffort reports whether s is a ticket's effort.
func ValidEffort(s string) bool {
	switch api.TicketEffort(s) {
	case api.EffortNone, api.EffortLow, api.EffortMedium, api.EffortHigh:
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
	t := toTicket(row.Ticket, row.Status, row.Source, row.Refined, labels)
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

func toTicket(t db.Ticket, status, source string, refined bool, labels []string) api.Ticket {
	if labels == nil {
		labels = []string{} // [] in JSON, not null
	}
	return api.Ticket{
		Id: t.ID, ProjectId: t.ProjectID, Title: t.Title, Description: t.Description,
		Type: api.TicketType(t.Type), Status: status, Priority: api.TicketPriority(t.Priority), Effort: api.TicketEffort(t.Effort),
		Source: source, Assignee: t.Assignee, Labels: labels, Position: int(t.Position), Refined: refined,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}
