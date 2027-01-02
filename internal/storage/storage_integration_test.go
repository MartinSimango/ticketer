//go:build integration

package storage_test

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

func TestMigrations_RoundTrip(t *testing.T) {
	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "m.db"))
	require.NoError(t, err)
	defer conn.Close()
	schema := func() (n int) {
		require.NoError(t, conn.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name NOT LIKE 'goose%' AND name NOT LIKE 'sqlite%'").Scan(&n))
		return n
	}

	m, err := storage.NewMigrator(conn)
	require.NoError(t, err)
	_, err = m.Up(t.Context())
	require.NoError(t, err)
	full := schema()
	assert.Positive(t, full)
	_, err = m.DownTo(t.Context(), 0)
	require.NoError(t, err)
	assert.Zero(t, schema(), "down migrations leave nothing behind")
	_, err = m.Up(t.Context())
	require.NoError(t, err)
	assert.Equal(t, full, schema())
}

func TestOpen(t *testing.T) {
	// A path that needs escaping in a database URL.
	name := "100% #1?"
	if runtime.GOOS == "windows" {
		name = "100% #1" // no file there can have a question mark
	}
	dir := filepath.Join(t.TempDir(), "Application Support", name)
	path := filepath.Join(dir, "ticketer.db")

	s, err := storage.Open(t.Context(), path)
	require.NoError(t, err)
	p, err := s.CreateProject(t.Context(), db.CreateProjectParams{ID: "PROJ-1", Key: "WEB", Name: "Web", CreatedAt: storage.Now()})
	require.NoError(t, err)
	require.NoError(t, s.Close())

	info, err := os.Stat(path)
	require.NoError(t, err)
	testsupport.AssertPrivate(t, info)

	s, err = storage.Open(t.Context(), path)
	require.NoError(t, err, "opening it again changes nothing")
	defer s.Close()
	got, err := s.GetProject(t.Context(), "web")
	require.NoError(t, err)
	assert.Equal(t, p, got)
}

func TestOpen_RefusesOtherFiles(t *testing.T) {
	old := filepath.Join(t.TempDir(), "renamed.db")
	conn, err := sql.Open("sqlite", old)
	require.NoError(t, err)
	_, err = conn.Exec("CREATE TABLE projects (id TEXT PRIMARY KEY); CREATE TABLE meta (key TEXT PRIMARY KEY)")
	require.NoError(t, err)
	require.NoError(t, conn.Close())
	text := filepath.Join(t.TempDir(), "notes.txt")
	require.NoError(t, os.WriteFile(text, []byte("not a database, but long enough to look at"), 0o600))

	for path, want := range map[string]string{
		old:         "old Ticketer app",
		text:        "not a database",
		t.TempDir(): "is a directory",
	} {
		before, _ := os.ReadFile(path)
		_, err := storage.Open(t.Context(), path)
		assert.ErrorContains(t, err, want)
		after, _ := os.ReadFile(path)
		assert.Equal(t, before, after, "the file is unchanged")
	}
}

func TestMigrations_KeepTickets(t *testing.T) {
	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "m.db"))
	require.NoError(t, err)
	defer conn.Close()
	m, err := storage.NewMigrator(conn)
	require.NoError(t, err)
	_, err = m.UpTo(t.Context(), 4) // 0.7.0
	require.NoError(t, err)
	_, err = conn.Exec(`INSERT INTO projects (id, key, name, created_at) VALUES ('PROJ-1', 'WEB', 'Web', 'now');
		INSERT INTO columns (project_id, slug, name, position) VALUES ('PROJ-1', 'todo', 'Todo', 0);
		INSERT INTO tickets (id, project_id, number, column_id, title, type, priority, position, created_at, updated_at)
			SELECT 'WEB-001', 'PROJ-1', 1, id, 'Old', 'bug', 'high', 0, 'now', 'now' FROM columns`)
	require.NoError(t, err)

	_, err = m.Up(t.Context())
	require.NoError(t, err)
	var title, effort string
	require.NoError(t, conn.QueryRow("SELECT title, effort FROM tickets").Scan(&title, &effort))
	assert.Equal(t, []string{"Old", "none"}, []string{title, effort})
	_, err = m.DownTo(t.Context(), 4)
	require.NoError(t, err)
	require.NoError(t, conn.QueryRow("SELECT title FROM tickets").Scan(&title))
	assert.Equal(t, "Old", title)
}

// Of runs from before their state was kept, only what is known is said.
func TestMigrations_StateOfOlderRuns(t *testing.T) {
	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "m.db"))
	require.NoError(t, err)
	defer conn.Close()
	m, err := storage.NewMigrator(conn)
	require.NoError(t, err)
	_, err = m.UpTo(t.Context(), 10) // 0.14.0
	require.NoError(t, err)
	_, err = conn.Exec(`INSERT INTO projects (id, key, name, created_at) VALUES ('PROJ-1', 'WEB', 'Web', 'now');
		INSERT INTO columns (project_id, slug, name, position) VALUES ('PROJ-1', 'todo', 'Todo', 0);
		INSERT INTO tickets (id, project_id, number, column_id, title, type, priority, position, created_at, updated_at)
			SELECT 'WEB-001', 'PROJ-1', 1, id, 'Old', 'bug', 'high', 0, 'now', 'now' FROM columns;
		INSERT INTO agent_runs (ticket_id, started_by, status, model, effort, agent, pid, created_at) VALUES
			('WEB-001', 'plugin:a', 'started', '', '', 'claude', 0, 'now'), ('WEB-001', 'plugin:a', 'started', '', '', 'codex', 7, 'now'),
			('WEB-001', 'plugin:a', 'failed', '', '', 'codex', 0, 'now')`)
	require.NoError(t, err)

	_, err = m.Up(t.Context())
	require.NoError(t, err)
	var states string
	require.NoError(t, conn.QueryRow("SELECT group_concat(state) FROM (SELECT state FROM agent_runs ORDER BY id)").Scan(&states))
	assert.Equal(t, "unknown,working,failed", states)
	_, err = m.DownTo(t.Context(), 10)
	require.NoError(t, err)
	var runs int
	require.NoError(t, conn.QueryRow("SELECT COUNT(*) FROM agent_runs").Scan(&runs))
	assert.Equal(t, 3, runs)
}

func TestForeignKeysAreEnforced(t *testing.T) {
	s := testsupport.NewStore(t)
	for i, key := range []string{"AAA", "BBB"} {
		_, err := s.CreateProject(t.Context(), db.CreateProjectParams{ID: fmt.Sprintf("PROJ-%d", i+1), Key: key, Name: key, CreatedAt: storage.Now()})
		require.NoError(t, err)
	}
	col, err := s.CreateColumn(t.Context(), db.CreateColumnParams{ProjectID: "PROJ-1", Slug: "todo", Name: "Todo"})
	require.NoError(t, err)

	ticket := db.CreateTicketParams{ID: "BBB-001", ProjectID: "PROJ-2", Number: 1, ColumnID: col.ID, Title: "x", Type: "task", Priority: "low", Effort: "none"}
	assert.ErrorContains(t, s.CreateTicket(t.Context(), ticket), "FOREIGN KEY", "a column of another project")
	ticket.ID, ticket.ProjectID = "AAA-001", "PROJ-1"
	require.NoError(t, s.CreateTicket(t.Context(), ticket))
	_, err = s.DeleteColumn(t.Context(), col.ID)
	assert.ErrorContains(t, err, "FOREIGN KEY", "a column that has tickets")
}

func TestTx_RollsBack(t *testing.T) {
	s := testsupport.NewStore(t)
	boom := errors.New("boom")
	create := func(q *storage.Queries) {
		_, err := q.CreateProject(t.Context(), db.CreateProjectParams{ID: "PROJ-1", Key: "WEB", Name: "Web", CreatedAt: storage.Now()})
		require.NoError(t, err)
	}
	require.ErrorIs(t, s.Tx(t.Context(), func(q *storage.Queries) error { create(q); return boom }), boom)
	assert.Panics(t, func() {
		_ = s.Tx(t.Context(), func(q *storage.Queries) error { create(q); panic("boom") })
	})
	projects, err := s.ListProjects(t.Context())
	require.NoError(t, err)
	assert.Empty(t, projects)
}

// The writers use several stores, as several processes would.
func TestTx_ConcurrentWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ticketer.db")
	stores := make([]*storage.Store, 4)
	for i := range stores {
		var err error
		stores[i], err = storage.Open(t.Context(), path)
		require.NoError(t, err)
		defer stores[i].Close()
	}
	const writers, each = 16, 10
	var wg sync.WaitGroup
	for i := range writers {
		s := stores[i%len(stores)]
		wg.Go(func() {
			for range each {
				// Reads before it writes, which is what breaks without an
				// immediate transaction.
				assert.NoError(t, s.Tx(t.Context(), func(q *storage.Queries) error {
					if _, err := q.ListProjects(t.Context()); err != nil {
						return err
					}
					_, err := q.NextProjectNumber(t.Context())
					return err
				}))
			}
		})
	}
	wg.Wait()
	n, err := stores[0].NextProjectNumber(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, writers*each+1, n)
}
