//go:build integration

package main_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// oldInstance is a daemon that has its data where Ticketer 0.1 had it, with one
// ticket. It returns the functions to run commands as that version did, with the
// old directory in the environment, and as this one does, without.
func oldInstance(t *testing.T) (i *instance, old, dir string, before, now func(args ...string) (int, string)) {
	t.Helper()
	home := t.TempDir()
	old = filepath.Join(home, ".local", "share", "Ticketer")
	if runtime.GOOS == "darwin" {
		old = filepath.Join(home, "Library", "Application Support", "Ticketer")
	}
	dir = filepath.Join(home, ".ticketer")
	i = &instance{t: t, port: freePort(t)}
	with := func(dataDir string) func(args ...string) (int, string) {
		return func(args ...string) (int, string) {
			t.Helper()
			cmd, out := command(t, i.port, args...)
			cmd.Env = append(cmd.Env, "HOME="+home, "USERPROFILE="+home, "XDG_DATA_HOME=", "TICKETER_CONFIG_DIR=", "TICKETER_DATA_DIR="+dataDir)
			_ = cmd.Run()
			return cmd.ProcessState.ExitCode(), out.String()
		}
	}
	before, now = with(old), with("")
	t.Cleanup(func() { now("daemon", "stop"); before("daemon", "stop") })
	for _, args := range [][]string{
		{"daemon", "start"}, {"project", "create", "WEB", "Web"}, {"ticket", "create", "WEB", "Kept"},
	} {
		code, out := before(args...)
		require.Zero(t, code, out)
	}
	require.NoError(t, os.WriteFile(filepath.Join(old, "tickets.db"), []byte("the Node app's"), 0o600))
	return i, old, dir, before, now
}

func TestMove_Restart(t *testing.T) {
	i, old, dir, before, now := oldInstance(t)

	code, out := now("ticket", "list")
	assert.Zero(t, code, out)
	assert.Contains(t, out, "Kept", "commands find the old daemon")
	code, out = now("serve")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, `"ticketer daemon stop" stops it`)
	code, out = now("import")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "already running")
	code, out = now("daemon", "start")
	assert.Zero(t, code, out)
	assert.Contains(t, out, "already running")
	assert.NoDirExists(t, dir, "nothing is moved while it is in use")

	pid := i.pid()
	code, out = now("daemon", "restart")
	require.Zero(t, code, out)
	assert.NotEqual(t, pid, i.pid())
	assert.FileExists(t, filepath.Join(dir, "ticketer.db"))
	assert.NoFileExists(t, filepath.Join(old, "ticketer.db"))
	b, err := os.ReadFile(filepath.Join(old, "tickets.db"))
	require.NoError(t, err)
	assert.Equal(t, "the Node app's", string(b))
	_, out = now("daemon", "status")
	assert.Regexp(t, `Data: +`+regexp.QuoteMeta(dir)+`\n`, out)
	_, out = now("ticket", "show", "WEB-001")
	assert.Contains(t, out, "Kept")

	// A program from before the move still names the old directory.
	_, out = before("daemon", "stop")
	assert.Contains(t, out, "Stopped")
	code, out = before("daemon", "start")
	require.Zero(t, code, out)
	_, out = before("ticket", "show", "WEB-001")
	assert.Contains(t, out, "Kept")
	assert.NoFileExists(t, filepath.Join(old, "ticketer.db"))
}

// TestMove_AfterCrash moves a database whose last changes are only in its WAL,
// of which a move that was interrupted took the first part.
func TestMove_AfterCrash(t *testing.T) {
	i, old, dir, _, now := oldInstance(t)
	kill(t, i.pid())
	info, err := os.Stat(filepath.Join(old, "ticketer.db-wal"))
	require.NoError(t, err)
	require.NotZero(t, info.Size())
	require.NoError(t, os.Mkdir(dir, 0o700))
	require.Eventually(t, func() bool { // Windows takes a moment to close its files
		return os.Rename(filepath.Join(old, "ticketer.db-wal"), filepath.Join(dir, "ticketer.db-wal")) == nil
	}, 10*time.Second, 20*time.Millisecond)

	code, out := now("daemon", "start")
	require.Zero(t, code, out)
	_, out = now("ticket", "show", "WEB-001")
	assert.Contains(t, out, "Kept")
	assert.NoFileExists(t, filepath.Join(old, "ticketer.db"))
}
