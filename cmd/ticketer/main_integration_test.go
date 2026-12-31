//go:build integration

package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	spec "github.com/MartinSimango/ticketer/api"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// binary is the ticketer executable the tests run, built once by TestMain.
var binary string

func TestMain(m *testing.M) {
	os.Exit(func() int {
		dir, err := os.MkdirTemp("", "ticketer-test")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(dir)
		binary = filepath.Join(dir, "ticketer")
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		out, err := exec.Command("go", "build", "-ldflags", "-X main.Version=v9.9.9-test -X github.com/MartinSimango/ticketer/internal/daemon.label=com.ticketer.daemon.test", "-o", binary, ".").CombinedOutput()
		if err != nil {
			fmt.Fprintf(os.Stderr, "build failed: %v\n%s", err, out)
			return 1
		}
		return m.Run()
	}())
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func command(t *testing.T, port int, args ...string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	cmd := exec.Command(binary, args...)
	home := t.TempDir() // so that the user's LaunchAgents are out of reach
	cmd.Env = append(os.Environ(), fmt.Sprintf("TICKETER_PORT=%d", port), "TICKETER_DATA_DIR="+t.TempDir(), "TICKETER_DB=", "TICKETER_SERVER=",
		"TICKETER_CONFIG_DIR="+t.TempDir(),
		"HOME="+home, "USERPROFILE="+home)
	cmd.Stdout, cmd.Stderr = &out, &out
	return cmd, &out
}

// terminate asks a `ticketer serve` to stop: with SIGTERM, or on Windows as
// `ticketer daemon stop` does.
func terminate(cmd *exec.Cmd) error {
	if runtime.GOOS != "windows" {
		return cmd.Process.Signal(syscall.SIGTERM)
	}
	var dir string
	for _, v := range cmd.Env { // the last one counts
		if value, ok := strings.CutPrefix(v, "TICKETER_DATA_DIR="); ok {
			dir = value
		}
	}
	serving, err := daemon.Current(dir)
	if err != nil {
		return err
	}
	if serving == nil || serving.PID != cmd.Process.Pid {
		return fmt.Errorf("it doesn't serve %s", dir)
	}
	return serving.RequestStop()
}

// kill ends a process without a chance to clean up.
func kill(t *testing.T, pid int) {
	t.Helper()
	p, err := os.FindProcess(pid)
	require.NoError(t, err)
	require.NoError(t, p.Kill())
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	require.NoError(t, err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, string(body)
}

func TestServe(t *testing.T) {
	stops := map[string]func(*exec.Cmd) error{"stop": terminate}
	if runtime.GOOS != "windows" { // where nothing can send Ctrl+C to one process
		stops["interrupt"] = func(cmd *exec.Cmd) error { return cmd.Process.Signal(syscall.SIGINT) }
	}
	for name, stop := range stops {
		t.Run(name, func(t *testing.T) {
			port := freePort(t)
			base := fmt.Sprintf("http://127.0.0.1:%d", port)
			cmd, out := command(t, port, "serve")
			require.NoError(t, cmd.Start())
			exited := make(chan error, 1)
			go func() { exited <- cmd.Wait() }()
			t.Cleanup(func() { _ = cmd.Process.Kill() })

			require.Eventually(t, func() bool {
				res, err := http.Get(base + "/health")
				if err != nil {
					return false
				}
				res.Body.Close()
				return res.StatusCode == http.StatusOK
			}, 10*time.Second, 20*time.Millisecond)

			var health map[string]any
			_, body := get(t, base+"/health")
			require.NoError(t, json.Unmarshal([]byte(body), &health))
			startedAt, err := time.Parse(time.RFC3339, fmt.Sprint(health["started_at"]))
			require.NoError(t, err)
			assert.WithinDuration(t, time.Now(), startedAt, time.Minute)
			assert.Equal(t, map[string]any{
				"status": "ok", "service": "ticketer", "version": "v9.9.9-test",
				"pid": float64(cmd.Process.Pid), "started_at": health["started_at"],
			}, health)
			status, served := get(t, base+"/openapi.yaml")
			assert.Equal(t, http.StatusOK, status)
			assert.Equal(t, string(spec.Versioned("v9.9.9-test")), served)
			assert.Contains(t, served, "\n  version: \"v9.9.9-test\"\n")

			require.NoError(t, stop(cmd))
			select {
			case err := <-exited:
				assert.NoError(t, err, "exit code should be 0; output:\n%s", out)
			case <-time.After(10 * time.Second):
				t.Fatal("did not exit")
			}
		})
	}
}

func TestServe_KeepsItsDataAndIgnoresTheOldDatabase(t *testing.T) {
	dir := t.TempDir()
	old := []byte("not a database: opening this would fail")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tickets.db"), old, 0o600))

	for i := range 2 {
		port := freePort(t)
		base := fmt.Sprintf("http://127.0.0.1:%d", port)
		cmd, out := command(t, port, "serve")
		cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+dir)
		require.NoError(t, cmd.Start())
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		require.Eventually(t, func() bool {
			res, err := http.Get(base + "/health")
			if err == nil {
				res.Body.Close()
			}
			return err == nil
		}, 10*time.Second, 20*time.Millisecond)
		if i == 0 {
			res, err := http.Post(base+"/api/v1/projects", "application/json", strings.NewReader(`{"key":"WEB","name":"Web"}`))
			require.NoError(t, err)
			res.Body.Close()
			require.Equal(t, http.StatusCreated, res.StatusCode)
		} else {
			_, projects := get(t, base+"/api/v1/projects")
			assert.Contains(t, projects, `"key":"WEB"`)
		}
		require.NoError(t, terminate(cmd))
		require.NoError(t, cmd.Wait(), "output:\n%s", out)
	}
	after, err := os.ReadFile(filepath.Join(dir, "tickets.db"))
	require.NoError(t, err)
	assert.Equal(t, old, after)
}

func TestServe_LoopbackOnly(t *testing.T) {
	port := freePort(t)
	cmd, _ := command(t, port, "serve")
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			c.Close()
		}
		return err == nil
	}, 10*time.Second, 20*time.Millisecond)

	addrs, err := net.InterfaceAddrs()
	require.NoError(t, err)
	for _, a := range addrs {
		ip := a.(*net.IPNet).IP
		if ip.IsLoopback() || ip.To4() == nil {
			continue
		}
		c, err := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), fmt.Sprint(port)), time.Second)
		if err == nil {
			c.Close()
		}
		assert.Error(t, err, "should not be reachable on %s", ip)
	}
}

func TestServe_PortInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	cmd, out := command(t, l.Addr().(*net.TCPAddr).Port, "serve")
	err = cmd.Run()
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit)
	assert.Equal(t, 1, exit.ExitCode())
	assert.Contains(t, out.String(), "ticketer: another program is using "+l.Addr().String())
}

func TestCommands(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		code     int
		contains string
	}{
		{"version", []string{"version"}, 0, "Command:  v9.9.9-test\nDaemon:   not running\n"},
		{"help", []string{"help"}, 0, "Usage:"},
		{"no command", nil, 2, "Usage:"},
		{"unknown command", []string{"nope"}, 2, `unknown command "nope"`},
		{"unexpected argument", []string{"serve", "extra"}, 2, "Usage:"},
		{"daemon help", []string{"daemon", "help"}, 0, "Usage: ticketer daemon"},
		{"daemon without a command", []string{"daemon"}, 2, "Usage: ticketer daemon"},
		{"unknown daemon command", []string{"daemon", "nope"}, 2, `unknown command "daemon nope"`},
		{"help of a command", []string{"help", "daemon"}, 0, "Usage: ticketer daemon"},
		{"help of an unknown command", []string{"help", "nope"}, 2, `unknown command "nope"`},
		{"daemon with an argument", []string{"daemon", "status", "extra"}, 2, `unexpected argument "extra"`},
		{"mcp with an argument", []string{"mcp", "extra"}, 2, "Usage: ticketer mcp"},
		{"import help", []string{"import", "-h"}, 0, "Usage: ticketer import"},
		{"import with an argument", []string{"import", "old.db"}, 2, `unexpected argument "old.db"`},
		{"import with an unknown flag", []string{"import", "--force"}, 2, "-force"},
		{"import with one-dash flags", []string{"import", "-dry-run", "-from=" + testsupport.Path("/old.db")}, 1, testsupport.Path("/old.db") + ": " + testsupport.NoFile},
		{"import without an old database", []string{"import"}, 1, "tickets.db: " + testsupport.NoFile},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, out := command(t, freePort(t), tc.args...)
			_ = cmd.Run()
			assert.Equal(t, tc.code, cmd.ProcessState.ExitCode())
			assert.Contains(t, out.String(), tc.contains)
		})
	}
}

func TestServe_LogsToAFileWithoutPrivateData(t *testing.T) {
	dir, port := t.TempDir(), freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	cmd, out := command(t, port, "serve")
	cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+dir)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	require.Eventually(t, func() bool {
		res, err := http.Get(base + "/health")
		if err == nil {
			res.Body.Close()
		}
		return err == nil
	}, 10*time.Second, 20*time.Millisecond)

	for _, body := range []string{`{"key":"WEB","name":"secret-name"}`, `{"key":"WEB","secret-field":1}`} {
		req, err := http.NewRequest("POST", base+"/api/v1/projects", strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test", "secret-header")
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		res.Body.Close()
	}
	get(t, base+"/api/v1/tickets?q=secret-query")
	get(t, base+"/secret-path")
	require.NoError(t, terminate(cmd))
	require.NoError(t, cmd.Wait(), "output:\n%s", out)

	path := filepath.Join(dir, "logs", "ticketer.log")
	logs, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, out.String(), string(logs), "the file has what stdout has")
	assert.Contains(t, string(logs), `"route":"GET /api/v1/tickets"`)
	assert.NotContains(t, string(logs), "secret-")
	info, err := os.Stat(path)
	require.NoError(t, err)
	testsupport.AssertPrivate(t, info)
}

func TestServe_RefusesBadConfiguration(t *testing.T) {
	for name, tc := range map[string]struct{ file, env, want string }{
		"malformed settings file": {file: `{"port":`, want: "settings.json"},
		"old database":            {env: "TICKETER_DATABASE=" + testsupport.Path("/x/tickets.db"), want: "old Ticketer app"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			cmd, out := command(t, freePort(t), "serve")
			cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+dir, tc.env)
			if tc.file != "" {
				require.NoError(t, os.Mkdir(filepath.Join(dir, "config"), 0o700))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "config", "settings.json"), []byte(tc.file), 0o600))
			}
			require.Error(t, cmd.Run())
			assert.Equal(t, 1, cmd.ProcessState.ExitCode())
			assert.Contains(t, out.String(), tc.want)
		})
	}
}
