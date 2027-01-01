// Package importer copies the database of the old app, tickets.db, into the
// daemon's. The old app is Ticketer as it was before this daemon, written in
// TypeScript. Its database is only ever read.
package importer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// Options say what to import.
type Options struct {
	From string // the old database
	To   string // the daemon's database; created if needed, and must have no projects
	// DryRun imports into a temporary database instead of To.
	DryRun bool
}

// Result describes a finished import.
type Result struct {
	Projects int
	Tickets  int
	Counts   []Count // every column of every project, in order
}

// Count is how many tickets a column has in each database.
type Count struct {
	Project string // key
	Status  string
	Source  int
	Target  int
}

// Run copies every project and ticket, or nothing if anything doesn't fit.
func Run(ctx context.Context, opts Options) (*Result, error) {
	src, err := readSource(ctx, opts.From)
	if err != nil {
		return nil, fmt.Errorf("can't read %s: %w", opts.From, err)
	}
	if err := src.check(); err != nil {
		return nil, fmt.Errorf("can't import %s: %w", opts.From, err)
	}

	to := opts.To
	if opts.DryRun {
		used, err := hasProjects(ctx, to)
		if err != nil {
			return nil, fmt.Errorf("can't read %s: %w", to, err)
		}
		if used {
			return nil, notEmpty(to)
		}
		dir, err := os.MkdirTemp("", "ticketer-import")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		to = filepath.Join(dir, "ticketer.db")
	}
	store, err := storage.Open(ctx, to)
	if err != nil {
		return nil, err
	}
	defer func() { _ = store.Close() }()

	var res *Result
	err = store.Tx(ctx, func(q *storage.Queries) error {
		existing, err := q.ListProjects(ctx)
		if err != nil {
			return err
		}
		if len(existing) > 0 {
			return notEmpty(to)
		}
		if err := src.write(ctx, q); err != nil {
			return fmt.Errorf("writing to %s: %w", to, err)
		}
		res, err = src.compare(ctx, q)
		return err
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func notEmpty(path string) error {
	return fmt.Errorf("%s already has projects; an import needs an empty database", path)
}

// hasProjects looks for projects in the daemon's database without creating or
// migrating it.
func hasProjects(ctx context.Context, path string) (bool, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	conn, err := openReadOnly(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()
	var n int
	err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'projects'").Scan(&n)
	if err != nil || n == 0 {
		return false, err
	}
	err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM projects").Scan(&n)
	return n > 0, err
}

// check fills in the tickets' numbers and positions. Its error names every
// row that doesn't fit the new database.
func (s *source) check() error {
	var problems []string
	keys := make(map[string]string, len(s.projects))
	for _, p := range s.projects {
		keys[p.ID] = p.Key
		if projectNumber(p.ID) == 0 {
			problems = append(problems, fmt.Sprintf("project %s: its id %q isn't PROJ-<number>", p.Key, p.ID))
		}
		if !service.ValidProjectKey(p.Key) {
			problems = append(problems, fmt.Sprintf("project %s: invalid key %q", p.ID, p.Key))
		}
	}
	rows := len(problems)

	for i := range s.tickets {
		t := &s.tickets[i]
		var wrong []string
		if key, ok := keys[t.ProjectID]; !ok {
			wrong = append(wrong, fmt.Sprintf("its project %q doesn't exist", t.ProjectID))
		} else if t.Number = ticketNumber(key, t.ID); t.Number == 0 {
			wrong = append(wrong, fmt.Sprintf("its id isn't %s-<number>, like %s", key, service.TicketID(key, 1)))
		}
		if !slices.ContainsFunc(service.DefaultColumns, func(c api.Column) bool { return c.Slug == t.status }) {
			wrong = append(wrong, fmt.Sprintf("unknown status %q", t.status))
		}
		if !service.ValidType(t.Type) {
			wrong = append(wrong, fmt.Sprintf("unknown type %q", t.Type))
		}
		if !service.ValidPriority(t.Priority) {
			wrong = append(wrong, fmt.Sprintf("unknown priority %q", t.Priority))
		}
		var ok bool
		if t.Position, ok = t.position.(int64); !ok {
			wrong = append(wrong, fmt.Sprintf("position %v isn't a whole number", t.position))
		}
		if len(wrong) > 0 {
			rows++
			problems = append(problems, fmt.Sprintf("ticket %q: %s", t.ID, strings.Join(wrong, "; ")))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%d row(s) don't fit, so nothing was imported:\n  %s", rows, strings.Join(problems, "\n  "))
}

// projectNumber is the n of PROJ-n, or 0 if id isn't one.
func projectNumber(id string) int64 {
	n := numberAfterDash(id)
	if n < 1 || service.ProjectID(n) != id {
		return 0
	}
	return n
}

// ticketNumber is the number in a ticket's id, or 0 if id isn't what the
// project with this key would give it.
func ticketNumber(key, id string) int64 {
	n := numberAfterDash(id)
	if n < 1 || service.TicketID(key, n) != id {
		return 0
	}
	return n
}

func numberAfterDash(id string) int64 {
	_, digits, _ := strings.Cut(id, "-")
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// write adds everything to an empty database.
func (s *source) write(ctx context.Context, q *storage.Queries) error {
	type column struct{ projectID, slug string }
	columns := make(map[column]int64)
	nextProject := int64(1)
	for _, p := range s.projects {
		if _, err := q.CreateProject(ctx, db.CreateProjectParams{ID: p.ID, Key: p.Key, Name: p.Name, CreatedAt: p.CreatedAt}); err != nil {
			return fmt.Errorf("project %s: %w", p.Key, err)
		}
		for _, c := range service.DefaultColumns {
			created, err := q.CreateColumn(ctx, db.CreateColumnParams{
				ProjectID: p.ID, Slug: c.Slug, Name: c.Name, Position: int64(c.Position), OnBoard: c.OnBoard,
			})
			if err != nil {
				return fmt.Errorf("project %s: %w", p.Key, err)
			}
			columns[column{p.ID, c.Slug}] = created.ID
		}
		nextProject = max(nextProject, projectNumber(p.ID)+1)
	}
	if err := q.SetNextProjectNumber(ctx, nextProject); err != nil {
		return err
	}

	nextTicket := make(map[string]int64)
	for _, t := range s.tickets {
		if err := q.CreateTicket(ctx, db.CreateTicketParams{
			ID: t.ID, ProjectID: t.ProjectID, Number: t.Number, ColumnID: columns[column{t.ProjectID, t.status}],
			Title: t.Title, Description: t.Description, Type: t.Type, Priority: t.Priority, Effort: string(api.EffortNone), Assignee: t.Assignee,
			Position: t.Position, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
		}); err != nil {
			return fmt.Errorf("ticket %s: %w", t.ID, err)
		}
		if err := q.SetTicketLabels(ctx, t.ID, service.NormalizeLabels([]string{t.labels})); err != nil {
			return fmt.Errorf("labels of ticket %s: %w", t.ID, err)
		}
		nextTicket[t.ProjectID] = max(nextTicket[t.ProjectID], t.Number+1)
	}
	for id, next := range nextTicket {
		if err := q.SetNextTicketNumber(ctx, db.SetNextTicketNumberParams{ID: id, NextTicketNumber: next}); err != nil {
			return err
		}
	}
	return nil
}

// compare counts the tickets on both sides, and fails if they differ.
func (s *source) compare(ctx context.Context, q *storage.Queries) (*Result, error) {
	type column struct{ projectID, slug string }
	from, to := make(map[column]int), make(map[column]int)
	for _, t := range s.tickets {
		from[column{t.ProjectID, t.status}]++
	}
	rows, err := q.ListTickets(ctx, db.ListTicketsParams{})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		to[column{r.Ticket.ProjectID, r.Status}]++
	}

	res := &Result{Projects: len(s.projects), Tickets: len(rows)}
	for _, p := range s.projects {
		for _, c := range service.DefaultColumns {
			k := column{p.ID, c.Slug}
			if from[k] != to[k] {
				return nil, fmt.Errorf("%s has %d %s ticket(s) but %d were imported, so the import was undone", p.Key, from[k], c.Slug, to[k])
			}
			res.Counts = append(res.Counts, Count{Project: p.Key, Status: c.Slug, Source: from[k], Target: to[k]})
		}
	}
	return res, nil
}
