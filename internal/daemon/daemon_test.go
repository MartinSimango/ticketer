//go:build unit

package daemon

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

func acquire(t *testing.T, cfg config.Config) *Lock {
	t.Helper()
	l, err := Acquire(cfg, CommandServe, "v1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Release() })
	return l
}

func TestAcquire(t *testing.T) {
	cfg := config.Config{DataDir: filepath.Join(t.TempDir(), "new"), Port: 4321}
	current, err := Current(cfg.DataDir)
	require.NoError(t, err)
	assert.Nil(t, current)

	l := acquire(t, cfg)
	current, err = Current(cfg.DataDir)
	require.NoError(t, err)
	assert.Equal(t, l.Instance(), *current)
	assert.Equal(t, os.Getpid(), current.PID)
	assert.Equal(t, "http://127.0.0.1:4321", current.URL)

	_, err = Acquire(cfg, CommandImport, "v1")
	var inUse *InUseError
	require.ErrorAs(t, err, &inUse)
	assert.Equal(t, current, inUse.Holder)
	assert.ErrorContains(t, err, "already running at http://127.0.0.1:4321")

	require.NoError(t, l.Release())
	current, err = Current(cfg.DataDir)
	require.NoError(t, err)
	assert.Nil(t, current)
	imp, err := Acquire(cfg, CommandImport, "v1")
	require.NoError(t, err)
	defer func() { _ = imp.Release() }()
	_, err = Acquire(cfg, CommandServe, "v1")
	assert.ErrorContains(t, err, `is in use by "ticketer import"`)
}

func TestAcquire_OneDatabaseInTwoDataDirectories(t *testing.T) {
	a := config.Config{DataDir: t.TempDir()}
	b := config.Config{DataDir: t.TempDir(), Database: a.DatabasePath()}
	first := acquire(t, a)
	_, err := Acquire(b, CommandServe, "v1")
	var inUse *InUseError
	require.ErrorAs(t, err, &inUse)

	require.NoError(t, os.WriteFile(a.DatabasePath(), nil, 0o600))
	b.Database = filepath.Join(b.DataDir, "link.db")
	require.NoError(t, os.Symlink(a.DatabasePath(), b.Database))
	_, err = Acquire(b, CommandServe, "v1")
	require.ErrorAs(t, err, &inUse, "through a link")

	require.NoError(t, first.Release())
	acquire(t, b)
}

func TestAcquire_RefusesABrokenLink(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	require.NoError(t, os.Symlink(testsupport.Path("/nowhere/x.db"), cfg.DatabasePath()))
	_, err := Acquire(cfg, CommandServe, "v1")
	assert.ErrorContains(t, err, "symbolic link")
	cfg.Database = filepath.Join(cfg.DataDir, "other.db")
	acquire(t, cfg) // the failure left nothing locked
}

// A state file is worth nothing unless its writer still has it locked.
func TestCurrent_IgnoresALeftover(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	leftover := fmt.Sprintf(`{"command":"serve","pid":%d}`, os.Getpid())
	path := filepath.Join(cfg.DataDir, stateFile)
	require.NoError(t, os.WriteFile(path, []byte(leftover), 0o600))

	// Even when a new daemon has the directory, but hasn't said so yet.
	l := &Lock{}
	busy, err := l.take(filepath.Join(cfg.DataDir, lockFile))
	require.NoError(t, err)
	require.False(t, busy)
	defer func() { _ = l.Release() }()

	current, err := Current(cfg.DataDir)
	require.NoError(t, err)
	assert.Nil(t, current)
}

func TestHealth_OnlyFromTheRightProcess(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		ok     bool
	}{
		"this daemon":     {200, `{"service":"ticketer","status":"ok","pid":42}`, true},
		"another daemon":  {200, `{"service":"ticketer","status":"ok","pid":43}`, false},
		"another program": {200, `{"service":"other","status":"ok","pid":42}`, false},
		"a web page":      {200, `<html>`, false},
		"an error":        {500, `{"service":"ticketer","status":"ok","pid":42}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			assert.Equal(t, tc.ok, health(t.Context(), Instance{PID: 42, URL: srv.URL}) != nil)
		})
	}
}

func TestPlist(t *testing.T) {
	j := job{
		program: "/opt/R&D/ticketer",
		env:     map[string]string{"TICKETER_PORT": "7000", "TICKETER_DATA_DIR": "/data/<a> b"},
		stderr:  "/data/<a> b/logs/stderr.log",
	}
	got := writePlist("com.ticketer.daemon", j)
	assert.Equal(t, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>com.ticketer.daemon</string>
	<key>ProgramArguments</key>
	<array>
		<string>/opt/R&amp;D/ticketer</string>
		<string>serve</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>TICKETER_DATA_DIR</key>
		<string>/data/&lt;a&gt; b</string>
		<key>TICKETER_PORT</key>
		<string>7000</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ExitTimeOut</key>
	<integer>12</integer>
	<key>StandardErrorPath</key>
	<string>/data/&lt;a&gt; b/logs/stderr.log</string>
</dict>
</plist>
`, string(got))

	parsed, err := parsePlist(got)
	require.NoError(t, err)
	assert.Equal(t, j, *parsed)

	without := writePlist("x", job{program: "/bin/ticketer"})
	assert.NotContains(t, string(without), "EnvironmentVariables")
	parsed, err = parsePlist(without)
	require.NoError(t, err)
	assert.Empty(t, parsed.env)

	for _, bad := range []string{"", "bplist00", "<plist/>", "<plist><dict/></plist>"} {
		_, err := parsePlist([]byte(bad))
		assert.Error(t, err, bad)
	}

	if plutil, err := exec.LookPath("plutil"); err == nil {
		path := filepath.Join(t.TempDir(), "x.plist")
		require.NoError(t, os.WriteFile(path, got, 0o600))
		out, err := exec.Command(plutil, "-convert", "json", "-o", "-", path).Output()
		require.NoError(t, err)
		var apple struct {
			ProgramArguments     []string
			EnvironmentVariables map[string]string
			KeepAlive            map[string]bool
		}
		require.NoError(t, json.Unmarshal(out, &apple))
		assert.Equal(t, []string{j.program, "serve"}, apple.ProgramArguments)
		assert.Equal(t, j.env, apple.EnvironmentVariables)
		assert.Equal(t, map[string]bool{"SuccessfulExit": false}, apple.KeepAlive)
	}
}

func TestTemporary(t *testing.T) {
	m := &Manager{tempDirs: []string{testsupport.Path("/tmp"), testsupport.Path("/var/folders")}}
	for exe, want := range map[string]bool{
		"/tmp/x/ticketer": true,
		"/var/folders/ab/T/go-build12/b001/exe/ticketer":  true,
		"/Users/a/Library/Caches/go-build/ab/cd/ticketer": true,
		"/usr/local/bin/ticketer":                         false,
		"/tmpfiles/ticketer":                              false,
	} {
		assert.Equal(t, want, m.temporary(testsupport.Path(exe)), exe)
	}
}

func TestEnvironment(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	wd, err := os.Getwd()
	require.NoError(t, err)
	t.Setenv("TICKETER_DATA_DIR", "data")
	t.Setenv("TICKETER_DATABASE", "x.db")
	t.Setenv("TICKETER_CONFIG_DIR", "scripts")
	t.Setenv("TICKETER_PORT", "7000")
	t.Setenv("TICKETER_LOG_LEVEL", "")
	env, err := environment()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(wd, "data"), env["TICKETER_DATA_DIR"])
	assert.Equal(t, filepath.Join(wd, "x.db"), env["TICKETER_DATABASE"])
	assert.Equal(t, filepath.Join(wd, "scripts"), env["TICKETER_CONFIG_DIR"])
	assert.Equal(t, "7000", env["TICKETER_PORT"])
	assert.NotContains(t, env, "TICKETER_LOG_LEVEL")
	assert.NotContains(t, env, "PATH")
}
