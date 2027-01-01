//go:build integration

package importer_test

import (
	"database/sql"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/importer"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// oldSchema is what lib/db.ts creates.
const oldSchema = `
CREATE TABLE projects (
  id         TEXT PRIMARY KEY,
  key        TEXT NOT NULL UNIQUE,
  name       TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE tickets (
  id          TEXT PRIMARY KEY,
  project_id  TEXT NOT NULL,
  title       TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  type        TEXT NOT NULL DEFAULT 'task',
  status      TEXT NOT NULL DEFAULT 'backlog',
  priority    TEXT NOT NULL DEFAULT 'medium',
  assignee    TEXT NOT NULL DEFAULT '',
  labels      TEXT NOT NULL DEFAULT '',
  position    INTEGER NOT NULL DEFAULT 0,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);`

const fixture = `
INSERT INTO projects VALUES
  ('PROJ-2', 'WEB', 'Web App', '2025-01-01T10:00:00.000Z'),
  ('PROJ-7', 'API', 'Backend — API', '2025-01-02T10:00:00.123Z'),
  ('PROJ-4', 'EMPTY', 'No tickets', '2025-01-03T10:00:00.000Z');
INSERT INTO tickets VALUES
  ('WEB-001', 'PROJ-2', 'First', 'Line one' || char(10) || 'line ''two'' 🎟️', 'story', 'backlog', 'low', 'Ada', 'zeta,Alpha,mid', 3, '2025-01-01T10:00:01.001Z', '2025-02-01T10:00:00.002Z'),
  ('WEB-012', 'PROJ-2', ' Spaces kept ', '', 'bug', 'done', 'urgent', '', '', 0, '2025-01-01T10:00:02.000Z', '2025-01-01T10:00:02.000Z'),
  ('WEB-003', 'PROJ-2', 'Same position', '', 'task', 'done', 'medium', 'Linus', 'ops', 0, '2025-01-01T10:00:03.000Z', '2025-01-01T10:00:03.000Z'),
  ('API-1000', 'PROJ-7', 'Big number', 'd', 'epic', 'under_review', 'high', 'Grace', 'a b', 41, '2025-01-02T10:00:01.000Z', '2025-01-02T10:00:01.000Z'),
  ('API-999', 'PROJ-7', 'Doing', 'd', 'task', 'in_progress', 'high', '', 'x,y', 5, '2025-01-02T10:00:01.000Z', '2025-01-02T10:00:01.000Z'),
  ('API-002', 'PROJ-7', 'Next', 'd', 'task', 'todo', 'high', '', '', 2, '2025-01-02T10:00:01.000Z', '2025-01-02T10:00:01.000Z');`

// oldApp opens a database as the old app does. It stays open, as the
// app's would, until the test ends or closes it.
func oldApp(t *testing.T, path string, statements ...string) *sql.DB {
	t.Helper()
	conn, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	exec(t, conn, "PRAGMA journal_mode = WAL")
	exec(t, conn, statements...)
	return conn
}

func exec(t *testing.T, conn *sql.DB, statements ...string) {
	t.Helper()
	for _, s := range statements {
		_, err := conn.Exec(s)
		require.NoError(t, err)
	}
}

// snapshot is the content of every file in dir, except the -shm: it is only
// the lock table and index that SQLite shares between processes.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".db-shm" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		require.NoError(t, err)
		files[e.Name()] = string(b)
	}
	return files
}

func open(t *testing.T, path string) *storage.Store {
	t.Helper()
	s, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func titles(t *testing.T, path string) (out []string) {
	t.Helper()
	tickets, err := service.NewTicketService(open(t, path)).List(t.Context(), service.TicketFilter{})
	require.NoError(t, err)
	for _, ticket := range tickets {
		out = append(out, ticket.Title)
	}
	return out
}

func TestRun_KeepsEveryField(t *testing.T) {
	from := filepath.Join(t.TempDir(), "tickets.db")
	oldApp(t, from, oldSchema, fixture)
	to := filepath.Join(t.TempDir(), "new", "ticketer.db")

	res, err := importer.Run(t.Context(), importer.Options{From: from, To: to})
	require.NoError(t, err)
	assert.Equal(t, 3, res.Projects)
	assert.Equal(t, 6, res.Tickets)
	require.Len(t, res.Counts, 15, "every column of every project")
	assert.Equal(t, importer.Count{Project: "WEB", Status: "backlog", Source: 1, Target: 1}, res.Counts[0])
	assert.Equal(t, importer.Count{Project: "WEB", Status: "todo"}, res.Counts[1])
	assert.Equal(t, importer.Count{Project: "WEB", Status: "done", Source: 2, Target: 2}, res.Counts[4])

	store := open(t, to)
	projects := service.NewProjectService(store)
	tickets := service.NewTicketService(store)

	gotProjects, err := projects.List(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []api.Project{
		{Id: "PROJ-2", Key: "WEB", Name: "Web App", CreatedAt: "2025-01-01T10:00:00.000Z"},
		{Id: "PROJ-7", Key: "API", Name: "Backend — API", CreatedAt: "2025-01-02T10:00:00.123Z"},
		{Id: "PROJ-4", Key: "EMPTY", Name: "No tickets", CreatedAt: "2025-01-03T10:00:00.000Z"},
	}, gotProjects)

	for _, p := range gotProjects {
		columns, err := service.NewColumnService(store).List(t.Context(), p.Key)
		require.NoError(t, err)
		assert.Equal(t, service.DefaultColumns, columns)
	}

	got, err := tickets.List(t.Context(), service.TicketFilter{})
	require.NoError(t, err)
	byID := make(map[string]api.Ticket)
	for _, ticket := range got {
		byID[ticket.Id] = ticket
	}
	assert.Equal(t, map[string]api.Ticket{
		"WEB-001": {
			Id: "WEB-001", ProjectId: "PROJ-2", Title: "First", Description: "Line one\nline 'two' 🎟️",
			Type: api.Story, Status: "backlog", Priority: api.Low, Effort: api.EffortNone, Assignee: "Ada", Labels: []string{"zeta", "Alpha", "mid"},
			Position: 3, CreatedAt: "2025-01-01T10:00:01.001Z", UpdatedAt: "2025-02-01T10:00:00.002Z",
		},
		"WEB-012": {
			Id: "WEB-012", ProjectId: "PROJ-2", Title: " Spaces kept ",
			Type: api.Bug, Status: "done", Priority: api.Urgent, Effort: api.EffortNone, Labels: []string{},
			Position: 0, CreatedAt: "2025-01-01T10:00:02.000Z", UpdatedAt: "2025-01-01T10:00:02.000Z",
		},
		"WEB-003": {
			Id: "WEB-003", ProjectId: "PROJ-2", Title: "Same position",
			Type: api.Task, Status: "done", Priority: api.Medium, Effort: api.EffortNone, Assignee: "Linus", Labels: []string{"ops"},
			Position: 0, CreatedAt: "2025-01-01T10:00:03.000Z", UpdatedAt: "2025-01-01T10:00:03.000Z",
		},
		"API-1000": {
			Id: "API-1000", ProjectId: "PROJ-7", Title: "Big number", Description: "d",
			Type: api.Epic, Status: "under_review", Priority: api.High, Effort: api.EffortNone, Assignee: "Grace", Labels: []string{"a b"},
			Position: 41, CreatedAt: "2025-01-02T10:00:01.000Z", UpdatedAt: "2025-01-02T10:00:01.000Z",
		},
		"API-999": {
			Id: "API-999", ProjectId: "PROJ-7", Title: "Doing", Description: "d",
			Type: api.Task, Status: "in_progress", Priority: api.High, Effort: api.EffortNone, Labels: []string{"x", "y"},
			Position: 5, CreatedAt: "2025-01-02T10:00:01.000Z", UpdatedAt: "2025-01-02T10:00:01.000Z",
		},
		"API-002": {
			Id: "API-002", ProjectId: "PROJ-7", Title: "Next", Description: "d",
			Type: api.Task, Status: "todo", Priority: api.High, Effort: api.EffortNone, Labels: []string{},
			Position: 2, CreatedAt: "2025-01-02T10:00:01.000Z", UpdatedAt: "2025-01-02T10:00:01.000Z",
		},
	}, byID)

	// New ids come after the highest imported ones.
	for key, id := range map[string]string{"WEB": "WEB-013", "API": "API-1001", "EMPTY": "EMPTY-001"} {
		ticket, err := tickets.Create(t.Context(), api.TicketCreate{Project: key, Title: "new"})
		require.NoError(t, err)
		assert.Equal(t, id, ticket.Id)
	}
	p, err := projects.Create(t.Context(), api.ProjectCreate{Key: "NEW", Name: "New"})
	require.NoError(t, err)
	assert.Equal(t, "PROJ-8", p.Id)
}

const walTicket = `INSERT INTO tickets (id, project_id, title, created_at, updated_at) VALUES ('WEB-013', 'PROJ-2', 'only in the WAL', 'now', 'now')`

// withWAL leaves the fixture in dir's database file and one more ticket only
// in its WAL. The app still has it open.
func withWAL(t *testing.T, dir string) (string, *sql.DB) {
	t.Helper()
	path := filepath.Join(dir, "tickets.db")
	app := oldApp(t, path, "PRAGMA wal_autocheckpoint = 0", oldSchema, fixture)
	exec(t, app, "PRAGMA wal_checkpoint(TRUNCATE)", walTicket)
	files := snapshot(t, dir)
	require.NotContains(t, files["tickets.db"], "only in the WAL")
	require.Contains(t, files["tickets.db-wal"], "only in the WAL")
	return path, app
}

// afterCrash is withWAL's database as a killed app leaves it: a WAL, but no
// -shm and nobody using it. The next to open it normally moves the WAL into
// the database file on closing.
func afterCrash(t *testing.T) string {
	t.Helper()
	live := t.TempDir()
	withWAL(t, live)
	dir := t.TempDir()
	for name, content := range snapshot(t, live) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	return filepath.Join(dir, "tickets.db")
}

func TestRun_ReadsTheWALAndLeavesTheSourceAlone(t *testing.T) {
	check := func(t *testing.T, from string) {
		before := snapshot(t, filepath.Dir(from))
		to := filepath.Join(t.TempDir(), "ticketer.db")
		_, err := importer.Run(t.Context(), importer.Options{From: from, To: to})
		require.NoError(t, err)
		assert.Contains(t, titles(t, to), "only in the WAL")
		// Not assert.Equal, which would print the whole files.
		after := snapshot(t, filepath.Dir(from))
		assert.Len(t, after, len(before))
		for name := range before {
			assert.True(t, before[name] == after[name], "%s changed", name)
		}
	}

	t.Run("while the app runs", func(t *testing.T) {
		from, app := withWAL(t, t.TempDir())
		check(t, from)
		exec(t, app, "UPDATE projects SET name = 'the app can still write'")
	})
	t.Run("after the app crashed", func(t *testing.T) {
		check(t, afterCrash(t))
	})
	t.Run("in a directory that can't be written", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("a directory has no mode there that keeps its owner from writing in it")
		}
		if os.Geteuid() == 0 {
			t.Skip("root can write anywhere")
		}
		from := afterCrash(t)
		dir := filepath.Dir(from)
		require.NoError(t, os.Chmod(from, 0o400))
		require.NoError(t, os.Chmod(from+"-wal", 0o400))
		require.NoError(t, os.Chmod(dir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		check(t, from)
	})
}

func TestRun_CleanlyClosedSource(t *testing.T) {
	for name, mode := range map[string]fs.FileMode{"writable directory": 0o700, "read-only directory": 0o500} {
		t.Run(name, func(t *testing.T) {
			if mode != 0o700 && runtime.GOOS == "windows" {
				t.Skip("a directory has no mode there that keeps its owner from writing in it")
			}
			dir := t.TempDir()
			from := filepath.Join(dir, "tickets.db")
			require.NoError(t, oldApp(t, from, oldSchema, fixture).Close())
			require.NoFileExists(t, from+"-wal")
			before, err := os.ReadFile(from)
			require.NoError(t, err)
			require.NoError(t, os.Chmod(dir, mode))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

			to := filepath.Join(t.TempDir(), "ticketer.db")
			_, err = importer.Run(t.Context(), importer.Options{From: from, To: to})
			require.NoError(t, err)
			assert.Len(t, titles(t, to), 6)
			after, err := os.ReadFile(from)
			require.NoError(t, err)
			assert.True(t, string(before) == string(after), "the database changed")
		})
	}
}

// The writer replaces a project together with its ticket. An import that read
// the projects and the tickets at different times would find an orphan.
func TestRun_ReadsOneMoment(t *testing.T) {
	from := filepath.Join(t.TempDir(), "tickets.db")
	app := oldApp(t, from, oldSchema)
	stop, stopped := make(chan struct{}), make(chan error, 1)
	go func() {
		for i := 1; ; i++ {
			select {
			case <-stop:
				stopped <- nil
				return
			default:
			}
			if _, err := app.Exec(fmt.Sprintf(`BEGIN;
				DELETE FROM projects;
				DELETE FROM tickets;
				INSERT INTO projects VALUES ('PROJ-%[1]d', 'P%[1]d', 'p', 'now');
				INSERT INTO tickets (id, project_id, title, created_at, updated_at) VALUES ('P%[1]d-001', 'PROJ-%[1]d', 't', 'now', 'now');
				COMMIT`, i)); err != nil {
				stopped <- err
				return
			}
		}
	}()
	for range 20 {
		res, err := importer.Run(t.Context(), importer.Options{From: from, To: filepath.Join(t.TempDir(), "ticketer.db"), DryRun: true})
		if !assert.NoError(t, err) {
			break
		}
		assert.Equal(t, res.Projects, res.Tickets)
	}
	close(stop)
	require.NoError(t, <-stopped)
}

func TestRun_RefusesRowsThatDontFit(t *testing.T) {
	ticket := func(set string) string { return "UPDATE tickets SET " + set + " WHERE id = 'WEB-012'" }
	for name, tc := range map[string]struct {
		change string
		want   []string
	}{
		"orphan":              {ticket("project_id = 'PROJ-9'"), []string{`WEB-012`, `project "PROJ-9" doesn't exist`}},
		"unknown status":      {ticket("status = 'blocked'"), []string{`WEB-012`, `unknown status "blocked"`}},
		"unknown type":        {ticket("type = 'chore'"), []string{`WEB-012`, `unknown type "chore"`}},
		"unknown priority":    {ticket("priority = 'p1'"), []string{`WEB-012`, `unknown priority "p1"`}},
		"id without a number": {ticket("id = 'WEB-abc'"), []string{`WEB-abc`, `WEB-<number>`}},
		"id of another key":   {ticket("id = 'API-012'"), []string{`API-012`, `WEB-<number>`}},
		"id not padded":       {ticket("id = 'WEB-12'"), []string{`WEB-12`, `WEB-<number>`}},
		"id zero":             {ticket("id = 'WEB-000'"), []string{`WEB-000`, `WEB-<number>`}},
		"no id":               {ticket("id = NULL"), []string{`""`, `WEB-<number>`}},
		"fractional position": {ticket("position = 1.5"), []string{`WEB-012`, `position 1.5`}},
		"project id":          {"UPDATE projects SET id = 'x' WHERE key = 'EMPTY'", []string{`EMPTY`, `"x"`, `PROJ-<number>`}},
		"project key":         {"UPDATE projects SET key = 'e-1' WHERE key = 'EMPTY'", []string{`PROJ-4`, `invalid key "e-1"`}},
		"several rows":        {"UPDATE tickets SET status = 'nope', type = 'odd' WHERE project_id = 'PROJ-2'", []string{"WEB-001", "WEB-003", "WEB-012", `status "nope"`, `type "odd"`, "3 row"}},
	} {
		t.Run(name, func(t *testing.T) {
			from := filepath.Join(t.TempDir(), "tickets.db")
			oldApp(t, from, oldSchema, fixture, tc.change)
			for _, dryRun := range []bool{false, true} {
				to := filepath.Join(t.TempDir(), "new", "ticketer.db")
				_, err := importer.Run(t.Context(), importer.Options{From: from, To: to, DryRun: dryRun})
				require.Error(t, err)
				for _, want := range tc.want {
					assert.ErrorContains(t, err, want)
				}
				assert.NoDirExists(t, filepath.Dir(to), "nothing is written")
			}
		})
	}
}

func TestRun_RefusesATargetWithProjects(t *testing.T) {
	from := filepath.Join(t.TempDir(), "tickets.db")
	oldApp(t, from, oldSchema, fixture)
	to := filepath.Join(t.TempDir(), "ticketer.db")
	projects := service.NewProjectService(open(t, to))
	_, err := projects.Create(t.Context(), api.ProjectCreate{Key: "MINE", Name: "Mine"})
	require.NoError(t, err)

	for _, dryRun := range []bool{false, true} {
		_, err = importer.Run(t.Context(), importer.Options{From: from, To: to, DryRun: dryRun})
		assert.ErrorContains(t, err, to+" already has projects")
	}
	got, err := projects.List(t.Context())
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "MINE", got[0].Key)
	assert.Empty(t, titles(t, to))
}

func TestRun_EmptyTarget(t *testing.T) {
	from := filepath.Join(t.TempDir(), "tickets.db")
	oldApp(t, from, oldSchema, fixture)
	to := filepath.Join(t.TempDir(), "ticketer.db")
	projects := service.NewProjectService(open(t, to))
	for i := range 9 { // uses up PROJ-1 to PROJ-9
		_, err := projects.Create(t.Context(), api.ProjectCreate{Key: fmt.Sprintf("OLD%d", i), Name: "Old"})
		require.NoError(t, err)
		require.NoError(t, projects.Delete(t.Context(), fmt.Sprintf("OLD%d", i)))
	}

	_, err := importer.Run(t.Context(), importer.Options{From: from, To: to, DryRun: true})
	require.NoError(t, err)
	assert.Empty(t, titles(t, to), "a dry run writes nothing")

	_, err = importer.Run(t.Context(), importer.Options{From: from, To: to})
	require.NoError(t, err)
	assert.Len(t, titles(t, to), 6)
	p, err := projects.Create(t.Context(), api.ProjectCreate{Key: "NEW", Name: "New"})
	require.NoError(t, err)
	assert.Equal(t, "PROJ-10", p.Id, "the counter never goes back")
}

func TestRun_DryRun(t *testing.T) {
	from := filepath.Join(t.TempDir(), "tickets.db")
	oldApp(t, from, oldSchema, fixture)
	to := filepath.Join(t.TempDir(), "new", "ticketer.db")
	res, err := importer.Run(t.Context(), importer.Options{From: from, To: to, DryRun: true})
	require.NoError(t, err)
	assert.Equal(t, 6, res.Tickets)
	assert.Equal(t, importer.Count{Project: "WEB", Status: "done", Source: 2, Target: 2}, res.Counts[4])
	assert.NoDirExists(t, filepath.Dir(to))
}

func TestRun_BadSource(t *testing.T) {
	dir := t.TempDir()
	text := filepath.Join(dir, "text.db")
	require.NoError(t, os.WriteFile(text, []byte("this is plain text, not a database, whatever its name says"), 0o600))
	other := filepath.Join(dir, "other.db")
	oldApp(t, other, "CREATE TABLE t (x)")

	for _, from := range []string{filepath.Join(dir, "missing.db"), text, other, dir} {
		t.Run(filepath.Base(from), func(t *testing.T) {
			to := filepath.Join(t.TempDir(), "new", "ticketer.db")
			_, err := importer.Run(t.Context(), importer.Options{From: from, To: to})
			assert.ErrorContains(t, err, from)
			assert.NoDirExists(t, filepath.Dir(to))
		})
	}
	assert.NoFileExists(t, filepath.Join(dir, "missing.db"))
}

func TestRun_RefusesToImportIntoTheSource(t *testing.T) {
	from, _ := withWAL(t, t.TempDir())
	before := snapshot(t, filepath.Dir(from))
	for _, dryRun := range []bool{false, true} {
		_, err := importer.Run(t.Context(), importer.Options{From: from, To: from, DryRun: dryRun})
		assert.ErrorContains(t, err, from)
	}
	assert.True(t, maps.Equal(before, snapshot(t, filepath.Dir(from))), "the source changed")
}
