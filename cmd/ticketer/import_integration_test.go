//go:build integration

package main_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// TestImport imports while another process, this test, has the old database
// open as the old app would. Most rows are only in the WAL.
func TestImport(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "tickets.db")
	app, err := sql.Open("sqlite", old)
	require.NoError(t, err)
	defer app.Close()
	app.SetMaxOpenConns(1)
	_, err = app.Exec(`PRAGMA journal_mode = WAL;
		CREATE TABLE projects (id TEXT PRIMARY KEY, key TEXT, name TEXT, created_at TEXT);
		CREATE TABLE tickets (id TEXT PRIMARY KEY, project_id TEXT, title TEXT, description TEXT, type TEXT, status TEXT,
			priority TEXT, assignee TEXT, labels TEXT, position INTEGER, created_at TEXT, updated_at TEXT);
		PRAGMA wal_checkpoint(TRUNCATE);
		INSERT INTO projects VALUES ('PROJ-1', 'WEB', 'Web', 'now');
		INSERT INTO tickets VALUES ('WEB-001', 'PROJ-1', 'One', '', 'task', 'todo', 'low', '', 'a,b', 0, 'now', 'now');`)
	require.NoError(t, err)
	read := func(path string) string {
		b, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(b)
	}
	database, wal := read(old), read(old+"-wal")
	require.NotEmpty(t, wal)

	run := func(args ...string) (int, string) {
		cmd, out := command(t, freePort(t), append([]string{"import"}, args...)...)
		cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+dir)
		_ = cmd.Run()
		return cmd.ProcessState.ExitCode(), out.String()
	}
	target := filepath.Join(dir, "ticketer.db")

	code, out := run("--dry-run")
	assert.Zero(t, code, out)
	assert.Contains(t, out, "nothing written")
	assert.NoFileExists(t, target)

	code, out = run()
	assert.Zero(t, code, out)
	assert.Contains(t, out, "Source: "+old)
	assert.Contains(t, out, "Target: "+target)
	assert.Regexp(t, `WEB +todo +1 +1\n`, out)
	assert.Regexp(t, `WEB +done +0 +0\n`, out)
	assert.Contains(t, out, "Imported 1 project(s) and 1 ticket(s).")

	code, out = run("--from", old)
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "already has projects")

	assert.True(t, database == read(old), "the database changed")
	assert.True(t, wal == read(old+"-wal"), "the WAL changed")
}
