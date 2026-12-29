package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// ProjectService manages projects. Each project is one board.
type ProjectService struct {
	store *storage.Store
}

// NewProjectService builds a ProjectService.
func NewProjectService(store *storage.Store) *ProjectService {
	return &ProjectService{store: store}
}

var projectKey = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

// ValidProjectKey reports whether key can be a project's key, e.g. WEB.
func ValidProjectKey(key string) bool { return projectKey.MatchString(key) }

// ProjectID builds a project's id, e.g. PROJ-1.
func ProjectID(number int64) string { return fmt.Sprintf("PROJ-%d", number) }

// DefaultColumns are what a new project starts with.
var DefaultColumns = []api.Column{
	{Slug: "backlog", Name: "Backlog", Position: 0, OnBoard: false},
	{Slug: "todo", Name: "Todo", Position: 1, OnBoard: true},
	{Slug: "in_progress", Name: "In Progress", Position: 2, OnBoard: true},
	{Slug: "under_review", Name: "Under Review", Position: 3, OnBoard: true},
	{Slug: "done", Name: "Done", Position: 4, OnBoard: true},
}

// List returns every project, oldest first.
func (s *ProjectService) List(ctx context.Context) ([]api.Project, error) {
	rows, err := s.store.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.Project, len(rows))
	for i, p := range rows {
		out[i] = toProject(p)
	}
	return out, nil
}

// Get returns the project with the given key or id.
func (s *ProjectService) Get(ctx context.Context, ref string) (*api.Project, error) {
	p, err := getProject(ctx, s.store.Queries, ref)
	if err != nil {
		return nil, err
	}
	out := toProject(p)
	return &out, nil
}

// Create adds a project with the default columns.
func (s *ProjectService) Create(ctx context.Context, in api.ProjectCreate) (*api.Project, error) {
	key := strings.ToUpper(strings.TrimSpace(in.Key))
	name := strings.TrimSpace(in.Name)
	var invalid []FieldError
	if !ValidProjectKey(key) {
		invalid = append(invalid, FieldError{"key", "key must be 2-10 chars, start with a letter, and be alphanumeric (e.g. WEB)"})
	}
	if name == "" {
		invalid = append(invalid, FieldError{"name", "name is required"})
	}
	if len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}

	var out api.Project
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		n, err := q.NextProjectNumber(ctx)
		if err != nil {
			return err
		}
		p, err := q.CreateProject(ctx, db.CreateProjectParams{
			ID: ProjectID(n), Key: key, Name: name, CreatedAt: storage.Now(),
		})
		if storage.IsDuplicate(err) {
			return NewError(CodeConflict, "Project key already exists: "+key, err)
		}
		if err != nil {
			return err
		}
		for _, c := range DefaultColumns {
			if _, err := q.CreateColumn(ctx, db.CreateColumnParams{
				ProjectID: p.ID, Slug: c.Slug, Name: c.Name, Position: int64(c.Position), OnBoard: c.OnBoard,
			}); err != nil {
				return err
			}
		}
		out = toProject(p)
		columns, err := listColumns(ctx, q, p.ID)
		if err != nil {
			return err
		}
		return events.Record(ctx, q, api.ProjectCreated, p.Key, p.ID, api.ProjectCreatedData{Project: out, Columns: columns})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Update renames a project.
func (s *ProjectService) Update(ctx context.Context, ref string, in api.ProjectUpdate) (*api.Project, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, NewValidationError(FieldError{"name", "name is required"})
	}
	var out api.Project
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, ref)
		if err != nil {
			return err
		}
		if p.Name == name {
			out = toProject(p)
			return nil
		}
		previous := api.ProjectPrevious{Name: &p.Name}
		renamed, err := q.RenameProject(ctx, db.RenameProjectParams{ID: p.ID, Name: name})
		if err != nil {
			return err
		}
		out = toProject(renamed)
		return events.Record(ctx, q, api.ProjectUpdated, p.Key, p.ID, api.ProjectUpdatedData{Project: out, Previous: previous})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete removes a project with its columns and tickets. Its one event covers
// them all.
func (s *ProjectService) Delete(ctx context.Context, ref string) error {
	return s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, ref)
		if err != nil {
			return err
		}
		if err := q.DeleteProjectTickets(ctx, p.ID); err != nil {
			return err
		}
		if _, err := q.DeleteProject(ctx, p.ID); err != nil {
			return err
		}
		return events.Record(ctx, q, api.ProjectDeleted, p.Key, p.ID, api.ProjectDeletedData{Project: toProject(p)})
	})
}

// getProject finds a project by key or id, or fails with CodeNotFound.
func getProject(ctx context.Context, q *storage.Queries, ref string) (db.Project, error) {
	p, err := q.GetProject(ctx, strings.TrimSpace(ref))
	if storage.IsNotFound(err) {
		return p, NewError(CodeNotFound, "Project not found: "+ref, err)
	}
	return p, err
}

func toProject(p db.Project) api.Project {
	return api.Project{Id: p.ID, Key: p.Key, Name: p.Name, CreatedAt: p.CreatedAt}
}
