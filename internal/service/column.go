package service

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// ColumnService manages the columns of projects.
type ColumnService struct {
	store *storage.Store
}

// NewColumnService builds a ColumnService.
func NewColumnService(store *storage.Store) *ColumnService {
	return &ColumnService{store: store}
}

// List returns a project's columns in order.
func (s *ColumnService) List(ctx context.Context, project string) ([]api.Column, error) {
	var out []api.Column
	err := s.store.ReadTx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		out, err = listColumns(ctx, q, p.ID)
		return err
	})
	return out, err
}

// Create adds a column at the end. Its slug comes from its name.
func (s *ColumnService) Create(ctx context.Context, project string, in api.ColumnCreate) (*api.Column, error) {
	name := strings.TrimSpace(in.Name)
	slug := slugify(name)
	if slug == "" {
		return nil, NewValidationError(FieldError{"name", "name must contain a letter or digit"})
	}
	var out api.Column
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		cols, err := q.ListColumns(ctx, p.ID)
		if err != nil {
			return err
		}
		var position int64
		if len(cols) > 0 {
			position = cols[len(cols)-1].Position + 1
		}
		c, err := q.CreateColumn(ctx, db.CreateColumnParams{
			ProjectID: p.ID, Slug: slug, Name: name, Position: position,
			OnBoard: in.OnBoard == nil || *in.OnBoard,
		})
		if storage.IsDuplicate(err) {
			return NewError(CodeConflict, fmt.Sprintf("%s already has a column %s", p.Key, slug), err)
		}
		if err != nil {
			return err
		}
		out = toColumn(c)
		return events.Record(ctx, q, api.ColumnCreated, p.Key, c.Slug, api.ColumnEventData{Column: out})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Update renames a column, or shows or hides it on the board. The slug stays.
func (s *ColumnService) Update(ctx context.Context, project, slug string, in api.ColumnUpdate) (*api.Column, error) {
	var out api.Column
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		c, err := getColumn(ctx, q, p, slug)
		if err != nil {
			return err
		}
		before := c
		var previous api.ColumnPrevious
		if in.Name != nil {
			if c.Name = strings.TrimSpace(*in.Name); c.Name == "" {
				return NewValidationError(FieldError{"name", "name can't be empty"})
			}
			previous.Name = ifChanged(before.Name, c.Name)
		}
		if in.OnBoard != nil {
			c.OnBoard = *in.OnBoard
			previous.OnBoard = ifChanged(before.OnBoard, c.OnBoard)
		}
		out = toColumn(c)
		if previous == (api.ColumnPrevious{}) {
			return nil
		}
		if _, err := q.UpdateColumn(ctx, db.UpdateColumnParams{ID: c.ID, Name: c.Name, OnBoard: c.OnBoard}); err != nil {
			return err
		}
		return events.Record(ctx, q, api.ColumnUpdated, p.Key, c.Slug, api.ColumnUpdatedData{Column: out, Previous: previous})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Reorder sets the order of a project's columns. slugs must name each once.
func (s *ColumnService) Reorder(ctx context.Context, project string, slugs []string) ([]api.Column, error) {
	var out []api.Column
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		cols, err := q.ListColumns(ctx, p.ID)
		if err != nil {
			return err
		}
		ids := make(map[string]int64, len(cols))
		for _, c := range cols {
			ids[c.Slug] = c.ID
		}
		if len(slugs) != len(cols) {
			return badOrder(cols)
		}
		order, changed := make([]int64, len(cols)), false
		for i, slug := range slugs {
			id, ok := ids[slug]
			if !ok { // unknown, or named twice
				return badOrder(cols)
			}
			delete(ids, slug)
			changed = changed || slug != cols[i].Slug
			order[i] = id
		}
		if changed {
			for i, id := range order {
				if err := q.SetColumnPosition(ctx, db.SetColumnPositionParams{ID: id, Position: int64(i)}); err != nil {
					return err
				}
			}
		}
		if out, err = listColumns(ctx, q, p.ID); err != nil || !changed {
			return err
		}
		return events.Record(ctx, q, api.ColumnReordered, p.Key, p.ID, api.ColumnsReorderedData{Columns: out})
	})
	return out, err
}

func badOrder(cols []db.Column) error {
	return NewValidationError(FieldError{"slugs", "slugs must name each column exactly once: " + slugList(cols)})
}

// Delete removes a column. Its tickets go to the end of column moveTo, which
// is required if there are any.
func (s *ColumnService) Delete(ctx context.Context, project, slug, moveTo string) error {
	return s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		c, err := getColumn(ctx, q, p, slug)
		if err != nil {
			return err
		}
		cols, err := q.ListColumns(ctx, p.ID)
		if err != nil {
			return err
		}
		if len(cols) == 1 {
			return NewError(CodeConflict, "a project needs at least one column", nil)
		}
		tickets, err := q.ListColumnOrder(ctx, c.ID)
		if err != nil {
			return err
		}
		if moveTo != "" {
			target, err := ticketColumn(ctx, q, p.ID, moveTo, "move_to")
			if err != nil {
				return err
			}
			if target.ID == c.ID {
				return NewValidationError(FieldError{"move_to", "move_to must be another column"})
			}
			if err := q.MoveAllTickets(ctx, c.ID, target.ID); err != nil {
				return err
			}
			for i, t := range tickets {
				if _, err := ticketMoved(ctx, q, p.Key, t.ID, c.Slug, i); err != nil {
					return err
				}
			}
		} else if len(tickets) > 0 {
			return NewError(CodeConflict, fmt.Sprintf("column %s has %d ticket(s); say where they go with move_to", c.Slug, len(tickets)), nil)
		}
		if _, err := q.DeleteColumn(ctx, c.ID); err != nil {
			return err
		}
		return events.Record(ctx, q, api.ColumnDeleted, p.Key, c.Slug, api.ColumnEventData{Column: toColumn(c)})
	})
}

func getColumn(ctx context.Context, q *storage.Queries, p db.Project, slug string) (db.Column, error) {
	c, err := q.GetColumn(ctx, db.GetColumnParams{ProjectID: p.ID, Slug: slug})
	if storage.IsNotFound(err) {
		return c, NewError(CodeNotFound, fmt.Sprintf("Column not found in %s: %s", p.Key, slug), err)
	}
	return c, err
}

// ticketColumn finds the column a request wants tickets in. An unknown one is
// invalid input in field, and the error lists the choices.
func ticketColumn(ctx context.Context, q *storage.Queries, projectID, slug, field string) (db.Column, error) {
	c, err := q.GetColumn(ctx, db.GetColumnParams{ProjectID: projectID, Slug: slug})
	if !storage.IsNotFound(err) {
		return c, err
	}
	cols, err := q.ListColumns(ctx, projectID)
	if err != nil {
		return c, err
	}
	return c, NewValidationError(FieldError{field, fmt.Sprintf("Invalid %s: %q (use one of: %s)", field, slug, slugList(cols))})
}

func listColumns(ctx context.Context, q *storage.Queries, projectID string) ([]api.Column, error) {
	rows, err := q.ListColumns(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]api.Column, len(rows))
	for i, c := range rows {
		out[i] = toColumn(c)
	}
	return out, nil
}

func slugList(cols []db.Column) string {
	slugs := make([]string, len(cols))
	for i, c := range cols {
		slugs[i] = c.Slug
	}
	return strings.Join(slugs, ", ")
}

// slugify turns a name into a slug: "In Review" becomes "in_review".
func slugify(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return strings.Join(words, "_")
}

func toColumn(c db.Column) api.Column {
	return api.Column{Slug: c.Slug, Name: c.Name, Position: int(c.Position), OnBoard: c.OnBoard}
}
