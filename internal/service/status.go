package service

import (
	"context"
	"fmt"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// CheckStatus fails unless the project has a column with this slug. Without a
// project, a default column or one of any project will do.
func (s *ColumnService) CheckStatus(ctx context.Context, project, slug string) error {
	return s.store.ReadTx(ctx, func(q *storage.Queries) error {
		if project != "" {
			p, err := getProject(ctx, q, project)
			if err != nil {
				return err
			}
			_, err = ticketColumn(ctx, q, p.ID, slug, "status")
			return err
		}
		for _, c := range DefaultColumns {
			if c.Slug == slug {
				return nil
			}
		}
		projects, err := q.ListProjects(ctx)
		if err != nil {
			return err
		}
		for _, p := range projects {
			_, err := q.GetColumn(ctx, db.GetColumnParams{ProjectID: p.ID, Slug: slug})
			if !storage.IsNotFound(err) {
				return err
			}
		}
		return NewValidationError(FieldError{"status", fmt.Sprintf("Invalid status: %q (no project has this column)", slug)})
	})
}
