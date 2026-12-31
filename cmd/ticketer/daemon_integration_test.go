//go:build integration

package main_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// instance is one data directory and port to run ticketer commands with.
type instance struct {
	t    *testing.T
	dir  string
	lua  string // the config directory
	port int
}

// newInstance stops the daemon when the test ends.
func newInstance(t *testing.T) *instance {
	i := &instance{t: t, dir: filepath.Join(t.TempDir(), "data dir"), lua: t.TempDir(), port: freePort(t)}
	t.Cleanup(func() { i.run("daemon", "stop") })
	return i
}

func (i *instance) run(args ...string) (int, string) {
	i.t.Helper()
	cmd, out := command(i.t, i.port, args...)
	cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+i.dir, "TICKETER_CONFIG_DIR="+i.lua)
	_ = cmd.Run()
	return cmd.ProcessState.ExitCode(), out.String()
}

func (i *instance) must(args ...string) string {
	i.t.Helper()
	code, out := i.run(args...)
	require.Zero(i.t, code, out)
	return out
}

func (i *instance) base() string { return fmt.Sprintf("http://127.0.0.1:%d", i.port) }

func (i *instance) pid() int {
	i.t.Helper()
	_, body := get(i.t, i.base()+"/health")
	var health struct{ PID int }
	require.NoError(i.t, json.Unmarshal([]byte(body), &health))
	return health.PID
}

func (i *instance) createProject() {
	i.t.Helper()
	res, err := http.Post(i.base()+"/api/v1/projects", "application/json", strings.NewReader(`{"key":"WEB","name":"Web"}`))
	require.NoError(i.t, err)
	res.Body.Close()
	require.Equal(i.t, http.StatusCreated, res.StatusCode)
}

func TestDaemon_StartStatusStop(t *testing.T) {
	i := newInstance(t)
	code, out := i.run("daemon", "status")
	assert.Equal(t, 4, code)
	assert.Regexp(t, `Status: +stopped`, out)
	assert.NoDirExists(t, i.dir, "status writes nothing")
	assert.Contains(t, i.must("daemon", "stop"), "not running")

	out = i.must("daemon", "start")
	pid := i.pid()
	assert.Equal(t, fmt.Sprintf("Ticketer is running at %s (pid %d)\n", i.base(), pid), out)

	out = i.must("daemon", "status")
	assert.Regexp(t, `Status: +running\n`, out)
	assert.Regexp(t, `Address: +`+i.base()+`\n`, out)
	assert.Regexp(t, fmt.Sprintf(`PID: +%d\n`, pid), out)
	assert.Regexp(t, `Version: +v9.9.9-test\n`, out)
	assert.Regexp(t, `Uptime: +\d+s\n`, out)

	assert.Contains(t, i.must("daemon", "start"), "already running")
	assert.Equal(t, pid, i.pid(), "a second start changes nothing")

	assert.Contains(t, i.must("daemon", "restart"), "is running at "+i.base())
	assert.NotEqual(t, pid, i.pid())

	assert.Contains(t, i.must("daemon", "stop"), "Stopped")
	code, _ = i.run("daemon", "status")
	assert.Equal(t, 4, code)
	_, err := http.Get(i.base() + "/health")
	assert.ErrorContains(t, err, testsupport.Refused)
}

func TestVersion(t *testing.T) {
	i := newInstance(t)
	assert.Equal(t, "v9.9.9-test\n", i.must("--version"))
	assert.Equal(t, "Command:  v9.9.9-test\nDaemon:   not running\n", i.must("version"))
	assert.NoDirExists(t, i.dir, "it writes nothing")

	i.must("daemon", "start")
	at := fmt.Sprintf("Command:  v9.9.9-test\nDaemon:   v9.9.9-test, at %s (pid %d)\n", i.base(), i.pid())
	assert.Equal(t, at, i.must("version"))
	other := newInstance(t)
	assert.Equal(t, at, other.must("version", "--server", i.base()))
	assert.Equal(t, "v9.9.9-test\n", i.must("--version"))
}

func TestDaemon_ConcurrentStarts(t *testing.T) {
	i := newInstance(t)
	var wg sync.WaitGroup
	started := make(chan string, 8)
	for range cap(started) {
		wg.Go(func() {
			code, out := i.run("daemon", "start")
			assert.Zero(t, code, out)
			started <- out
		})
	}
	wg.Wait()
	close(started)
	fresh := 0
	for out := range started {
		assert.Contains(t, out, fmt.Sprintf("(pid %d)", i.pid()))
		if !strings.Contains(out, "already") {
			fresh++
		}
	}
	assert.Equal(t, 1, fresh)
}

// Two servers on one data directory, and on one database.
func TestServe_OneInstance(t *testing.T) {
	first := newInstance(t)
	first.must("daemon", "start")
	first.createProject()

	second := newInstance(t)
	second.dir = first.dir
	code, out := second.run("serve")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "already running at "+first.base())
	assert.Contains(t, out, fmt.Sprintf("pid %d", first.pid()))
	assert.NotContains(t, out, "goroutine")

	other := newInstance(t)
	t.Setenv("TICKETER_DATABASE", filepath.Join(first.dir, "ticketer.db"))
	code, out = other.run("serve")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "ticketer.db is in use by another Ticketer process")
	code, out = other.run("daemon", "start")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "the daemon didn't start: the database")

	_, projects := get(t, first.base()+"/api/v1/projects")
	assert.Contains(t, projects, `"key":"WEB"`)
}

func TestDaemon_RecoversFromBeingKilled(t *testing.T) {
	i := newInstance(t)
	i.must("daemon", "start")
	i.createProject()
	pid := i.pid()
	kill(t, pid)
	require.Eventually(t, func() bool {
		code, _ := i.run("daemon", "status")
		return code == 4
	}, 10*time.Second, 20*time.Millisecond)

	assert.NotContains(t, i.must("daemon", "start"), "already")
	assert.NotEqual(t, pid, i.pid())
	_, projects := get(t, i.base()+"/api/v1/projects")
	assert.Contains(t, projects, `"key":"WEB"`)

	i.must("daemon", "stop")
	conn, err := sql.Open("sqlite", filepath.Join(i.dir, "ticketer.db"))
	require.NoError(t, err)
	defer conn.Close()
	var check string
	require.NoError(t, conn.QueryRow("PRAGMA integrity_check").Scan(&check))
	assert.Equal(t, "ok", check)
}

func TestDaemon_StartExplainsFailures(t *testing.T) {
	t.Run("port in use", func(t *testing.T) {
		// It answers like a web server, but it isn't Ticketer.
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		srv := &http.Server{Handler: http.NotFoundHandler()}
		go func() { _ = srv.Serve(l) }()
		defer srv.Close()
		i := newInstance(t)
		i.port = l.Addr().(*net.TCPAddr).Port
		code, out := i.run("daemon", "start")
		assert.Equal(t, 1, code)
		assert.Contains(t, out, "ticketer: the daemon didn't start: another program is using "+l.Addr().String())
		assert.Contains(t, out, "Log: "+filepath.Join(i.dir, "logs", "ticketer.log"))
		code, _ = i.run("daemon", "status")
		assert.Equal(t, 4, code)
	})
	t.Run("malformed settings", func(t *testing.T) {
		i := newInstance(t)
		require.NoError(t, os.MkdirAll(filepath.Join(i.dir, "config"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(i.dir, "config", "settings.json"), []byte(`{"port":`), 0o600))
		code, out := i.run("daemon", "start")
		assert.Equal(t, 1, code)
		assert.Contains(t, out, "settings.json")
		assert.Contains(t, out, "is not valid JSON")
	})
}

func TestImport_RefusesWhileTheDaemonRuns(t *testing.T) {
	i := newInstance(t)
	i.must("daemon", "start")
	code, out := i.run("import")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "already running")
}

func TestDaemon_InstallRefusesTemporaryExecutables(t *testing.T) {
	want := "is a temporary file"
	if runtime.GOOS != "darwin" {
		want = "only supported on macOS"
	}
	code, out := newInstance(t).run("daemon", "install")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, want)
}
