package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// SourceService manages the sources of projects: the folders with their code.
//
// Only a person may change them, since they say where an agent works. So they
// are settings, like webhooks, and changes to them make no events: those would
// also tell webhook receivers what folders the user has.
type SourceService struct {
	store  *storage.Store
	checks sync.Map // path → *folderCheck that is running
}

// NewSourceService builds a SourceService.
func NewSourceService(store *storage.Store) *SourceService {
	return &SourceService{store: store}
}

// List returns a project's sources by name.
func (s *SourceService) List(ctx context.Context, project string) ([]api.Source, error) {
	var rows []db.Source
	err := s.store.ReadTx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		rows, err = q.ListSources(ctx, p.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]api.Source, len(rows))
	var wg sync.WaitGroup
	for i, row := range rows {
		wg.Go(func() { out[i] = s.toSource(row) })
	}
	wg.Wait()
	return out, nil
}

// Create adds a source. Its slug comes from its name, which is that of the
// folder if none is given.
func (s *SourceService) Create(ctx context.Context, project string, in api.SourceCreate) (*api.Source, error) {
	path, err := s.folder(in.Path)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(deref(in.Name))
	if name == "" {
		name = filepath.Base(path)
	}
	slug := slugify(name)
	if slug == "" {
		return nil, NewValidationError(FieldError{"name", "name must contain a letter or digit"})
	}
	git, err := gitAddress(deref(in.GitUrl))
	if err != nil {
		return nil, err
	}
	var row db.Source
	err = s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		row, err = q.CreateSource(ctx, db.CreateSourceParams{ProjectID: p.ID, Slug: slug, Name: name, Path: path, GitUrl: git})
		if storage.IsDuplicate(err) {
			return NewError(CodeConflict, fmt.Sprintf("%s already has a source %s; give this one another name", p.Key, slug), err)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	out := s.toSource(row)
	return &out, nil
}

// Update changes the given fields. The slug stays.
func (s *SourceService) Update(ctx context.Context, project, slug string, in api.SourceUpdate) (*api.Source, error) {
	// Before the transaction, since it looks at the disk.
	var path, git string
	var err error
	if in.Path != nil {
		if path, err = s.folder(*in.Path); err != nil {
			return nil, err
		}
	}
	if in.GitUrl != nil {
		if git, err = gitAddress(*in.GitUrl); err != nil {
			return nil, err
		}
	}
	var row db.Source
	err = s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		if row, err = getSource(ctx, q, p, slug); err != nil {
			return err
		}
		if in.Name != nil {
			if row.Name = strings.TrimSpace(*in.Name); row.Name == "" {
				return NewValidationError(FieldError{"name", "name can't be empty"})
			}
		}
		if in.Path != nil {
			row.Path = path
		}
		if in.GitUrl != nil {
			row.GitUrl = git
		}
		return q.UpdateSource(ctx, db.UpdateSourceParams{ID: row.ID, Name: row.Name, Path: row.Path, GitUrl: row.GitUrl})
	})
	if err != nil {
		return nil, err
	}
	out := s.toSource(row)
	return &out, nil
}

// Delete removes a source, but nothing on the disk. Tickets that named it then
// name none.
func (s *SourceService) Delete(ctx context.Context, project, slug string) error {
	return s.store.Tx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		row, err := getSource(ctx, q, p, slug)
		if err != nil {
			return err
		}
		tickets, err := q.ListSourceTickets(ctx, &row.ID)
		if err != nil {
			return err
		}
		for _, id := range tickets {
			if err := q.ClearTicketSource(ctx, db.ClearTicketSourceParams{ID: id, UpdatedAt: storage.Now()}); err != nil {
				return err
			}
			_, t, err := getTicket(ctx, q, id)
			if err != nil {
				return err
			}
			if err := events.Record(ctx, q, api.TicketUpdated, p.Key, id, api.TicketUpdatedData{
				Ticket: *t, Previous: api.TicketPrevious{Source: &row.Slug},
			}); err != nil {
				return err
			}
		}
		_, err = q.DeleteSource(ctx, row.ID)
		return err
	})
}

func getSource(ctx context.Context, q *storage.Queries, p db.Project, slug string) (db.Source, error) {
	row, err := q.GetSource(ctx, db.GetSourceParams{ProjectID: p.ID, Slug: slug})
	if storage.IsNotFound(err) {
		return row, NewError(CodeNotFound, fmt.Sprintf("Source not found in %s: %s", p.Key, slug), err)
	}
	return row, err
}

// ticketSource finds the source that a ticket is to name, or nil for "". An
// unknown one is invalid input, and the error lists the choices.
func ticketSource(ctx context.Context, q *storage.Queries, projectID, slug string) (*int64, error) {
	if slug == "" {
		return nil, nil
	}
	rows, err := q.ListSources(ctx, projectID)
	if err != nil {
		return nil, err
	}
	slugs := make([]string, len(rows))
	for i, row := range rows {
		if slugs[i] = row.Slug; row.Slug == slug {
			return &row.ID, nil
		}
	}
	choices := "the project has no sources"
	if len(slugs) > 0 {
		choices = "use one of: " + strings.Join(slugs, ", ")
	}
	return nil, NewValidationError(FieldError{"source", fmt.Sprintf("Invalid source: %q (%s)", slug, choices)})
}

func (s *SourceService) toSource(row db.Source) api.Source {
	return api.Source{Slug: row.Slug, Name: row.Name, Path: row.Path, GitUrl: row.GitUrl, Found: s.found(row.Path)}
}

// folder checks the path of a source, and returns it in full.
func (s *SourceService) folder(path string) (string, error) {
	invalid := func(format string, args ...any) error {
		return NewValidationError(FieldError{"path", fmt.Sprintf(format, args...)})
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return "", invalid("path is required")
	}
	if rest, ok := strings.CutPrefix(path, "~"); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", invalid("~ can't be used here, since there is no home folder")
		}
		path = home + rest
	}
	if strings.ContainsFunc(path, unicode.IsControl) {
		return "", invalid("path can't contain control characters")
	}
	if !filepath.IsAbs(path) {
		return "", invalid("path must be a full path, such as /Users/ada/code/web or ~/code/web")
	}
	if path = filepath.Clean(path); !s.found(path) {
		return "", invalid("there is no folder %s", path)
	}
	return path, nil
}

type folderCheck struct {
	done  chan struct{}
	found bool
}

// found reports whether there is a folder at path. A network drive that is
// gone can take minutes to say so. That must not hold up the board, so after a
// second the folder counts as gone too, and nobody asks a second time meanwhile.
func (s *SourceService) found(path string) bool {
	check := &folderCheck{done: make(chan struct{})}
	if running, ok := s.checks.LoadOrStore(path, check); ok {
		check = running.(*folderCheck)
	} else {
		go func() {
			info, err := os.Stat(path)
			check.found = err == nil && info.IsDir()
			s.checks.Delete(path)
			close(check.done)
		}()
	}
	select {
	case <-check.done:
		return check.found
	case <-time.After(time.Second):
		return false
	}
}

// scpAddress is Git's short form for SSH, such as git@github.com:ada/web.git.
var scpAddress = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*@)?[A-Za-z0-9][A-Za-z0-9.-]*:[^\s:/\\-][^\s]*$`)

// gitAddress checks the address of a Git repository; "" is none. It is shown
// in many places and given to agents, so it can't hold a password or token. The
// errors don't quote it, as it may.
func gitAddress(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", nil
	}
	if err := checkGitAddress(address); err != nil {
		return "", NewValidationError(FieldError{"git_url", "git_url " + err.Error()})
	}
	return address, nil
}

func checkGitAddress(address string) error {
	wrong := errors.New("must be an address such as https://github.com/ada/web.git or git@github.com:ada/web.git")
	if strings.ContainsFunc(address, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return wrong
	}
	if !strings.Contains(address, "://") {
		if !scpAddress.MatchString(address) {
			return wrong
		}
		return nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") || !slices.Contains([]string{"https", "http", "ssh", "git"}, u.Scheme) {
		return wrong
	}
	_, hasPassword := u.User.Password()
	// Over HTTP a token can also be the user name. Over SSH the name is no secret.
	if hasPassword || u.User != nil && u.Scheme != "ssh" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("can't contain a user, password or token. Git keeps those itself")
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
