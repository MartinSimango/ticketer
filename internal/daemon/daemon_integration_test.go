//go:build integration

package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

const testLabel = "com.ticketer.daemon.test"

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
		out, err := exec.Command("go", "build", "-ldflags",
			"-X github.com/MartinSimango/ticketer/internal/daemon.label="+testLabel, "-o", binary, "../../cmd/ticketer").CombinedOutput()
		if err != nil {
			fmt.Fprintf(os.Stderr, "build failed: %v\n%s", err, out)
			return 1
		}
		return m.Run()
	}())
}

// fakeLaunchd runs jobs as launchd would, except that it doesn't restart them.
type fakeLaunchd struct {
	t     *testing.T
	mu    sync.Mutex
	jobs  map[string]*exec.Cmd // by target; the process may be gone
	calls []string
	home  string // of the jobs, or "" for an empty one
}

func (f *fakeLaunchd) launchctl(_ context.Context, args ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if args[0] != "print" {
		f.calls = append(f.calls, args[0])
	}
	switch args[0] {
	case "print":
		if f.jobs[args[1]] == nil {
			return exec.Command("false").Run()
		}
	case "bootstrap":
		b, err := os.ReadFile(args[2])
		if err != nil {
			return err
		}
		j, err := parsePlist(b)
		if err != nil {
			return err
		}
		stderr, err := os.OpenFile(j.stderr, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer stderr.Close()
		cmd := exec.Command(j.program, "serve")
		cmd.Stderr = stderr
		home := f.home
		if home == "" {
			home = f.t.TempDir()
		}
		cmd.Env = []string{"HOME=" + home}
		for k, v := range j.env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		f.jobs[args[1]+"/"+testLabel] = cmd
	case "bootout":
		cmd := f.jobs[args[1]]
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
		delete(f.jobs, args[1])
	default:
		return errors.New("unexpected launchctl " + args[0])
	}
	return nil
}

// needsLaunchd skips a test on Windows: `daemon install` is for macOS. Linux
// can run them, with launchd's stand-in.
func needsLaunchd(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("there is no LaunchAgent on Windows")
	}
}

// newManager returns a Manager for a new data directory and a free port, with
// no LaunchAgent installed, and launchd's stand-in.
func newManager(t *testing.T) (*Manager, *fakeLaunchd) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Setenv("TICKETER_PORT", strconv.Itoa(l.Addr().(*net.TCPAddr).Port))
	require.NoError(t, l.Close())
	dir := t.TempDir()
	t.Setenv("TICKETER_DATA_DIR", dir)
	t.Setenv("TICKETER_CONFIG_DIR", t.TempDir())

	launchd := &fakeLaunchd{t: t, jobs: map[string]*exec.Cmd{}}
	m, err := New(dir)
	require.NoError(t, err)
	m.executable, m.tempDirs = binary, nil
	if runtime.GOOS != "windows" {
		m.agent = &launchAgent{label: testLabel, dir: filepath.Join(t.TempDir(), "LaunchAgents"), domain: "gui/0", launchctl: launchd.launchctl}
	}
	t.Cleanup(func() {
		_, err := m.Stop(context.Background())
		assert.NoError(t, err)
	})
	return m, launchd
}

func TestManager_StopTimesOut(t *testing.T) {
	m, _ := newManager(t)
	d, started, err := m.Start(t.Context())
	require.NoError(t, err)
	assert.True(t, started)

	require.NoError(t, suspend(d.PID))
	t.Cleanup(func() { _ = resume(d.PID) }) // before Stop
	m.stopTimeout = 200 * time.Millisecond
	_, err = m.Stop(t.Context())
	assert.ErrorContains(t, err, fmt.Sprintf("the daemon (pid %d) didn't stop within 200ms\nLog: ", d.PID))

	m.startTimeout = 200 * time.Millisecond
	_, _, err = m.Start(t.Context())
	assert.ErrorContains(t, err, "didn't answer within 200ms\nLog: ")
	m.stopTimeout = 10 * time.Second
}

func TestManager_NeverSignalsAPidFromALeftover(t *testing.T) {
	m, _ := newManager(t)
	bystander := exec.Command("sleep", "60")
	if runtime.GOOS == "windows" {
		bystander = exec.Command("ping", "-n", "60", "127.0.0.1")
	}
	require.NoError(t, bystander.Start())
	exited := make(chan struct{})
	go func() { _ = bystander.Wait(); close(exited) }()
	defer func() { _ = bystander.Process.Kill(); <-exited }()
	require.NoError(t, os.WriteFile(filepath.Join(m.dataDir, stateFile),
		fmt.Appendf(nil, `{"command":"serve","pid":%d}`, bystander.Process.Pid), 0o600))

	d, err := m.Stop(t.Context())
	require.NoError(t, err)
	assert.Nil(t, d)
	select {
	case <-exited:
		t.Fatal("the bystander was stopped")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestManager_FindsAForegroundServer(t *testing.T) {
	m, _ := newManager(t)
	serve := exec.Command(binary, "serve")
	require.NoError(t, serve.Start())
	defer func() { _ = serve.Process.Kill() }()
	require.Eventually(t, func() bool {
		s, err := m.Status(t.Context())
		return err == nil && s.Health != nil
	}, 10*time.Second, pollInterval)

	d, started, err := m.Start(t.Context())
	require.NoError(t, err)
	assert.False(t, started)
	assert.Equal(t, serve.Process.Pid, d.PID)
	_, err = m.Stop(t.Context())
	require.NoError(t, err)
	assert.NoError(t, serve.Wait())
}

func TestManager_LaunchAgent(t *testing.T) {
	needsLaunchd(t)
	m, launchd := newManager(t)
	ctx := t.Context()
	direct, _, err := m.Start(ctx)
	require.NoError(t, err)
	removed, err := m.Uninstall(ctx)
	require.NoError(t, err)
	assert.False(t, removed)

	d, err := m.Install(ctx)
	require.NoError(t, err)
	assert.NotEqual(t, direct.PID, d.PID, "launchd's daemon replaces the other one")
	s, err := m.Status(ctx)
	require.NoError(t, err)
	assert.True(t, s.Installed)
	assert.False(t, s.OtherProgram)
	assert.NotNil(t, s.Health)
	another := *m
	another.executable = os.Args[0]
	s, err = another.Status(ctx)
	require.NoError(t, err)
	assert.True(t, s.OtherProgram)

	_, started, err := m.Start(ctx)
	require.NoError(t, err)
	assert.False(t, started)
	_, err = m.Restart(ctx)
	require.NoError(t, err)
	stopped, err := m.Stop(ctx)
	require.NoError(t, err)
	assert.NotNil(t, stopped)
	assert.FileExists(t, m.agent.path(), "it starts again at login")
	d, started, err = m.Start(ctx)
	require.NoError(t, err)
	assert.True(t, started)
	assert.Equal(t, []string{"bootstrap", "bootout", "bootstrap", "bootout", "bootstrap"}, launchd.calls)

	p, err := os.FindProcess(d.PID)
	require.NoError(t, err)
	require.NoError(t, p.Kill())
	require.Eventually(t, func() bool {
		current, err := Current(m.dataDir)
		return err == nil && current == nil
	}, 10*time.Second, pollInterval)
	_, started, err = m.Start(ctx)
	require.NoError(t, err)
	assert.True(t, started, "after a crash the job is still loaded")

	removed, err = m.Uninstall(ctx)
	require.NoError(t, err)
	assert.True(t, removed)
	assert.NoFileExists(t, m.agent.path())
	s, err = m.Status(ctx)
	require.NoError(t, err)
	assert.False(t, s.Installed)
	assert.Nil(t, s.Daemon)
}

func TestManager_FailedInstallIsUndone(t *testing.T) {
	needsLaunchd(t)
	m, launchd := newManager(t)
	l, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("TICKETER_PORT"))
	require.NoError(t, err)
	defer l.Close()
	_, err = m.Install(t.Context())
	assert.ErrorContains(t, err, "the daemon didn't start: another program is using "+l.Addr().String())
	assert.NoFileExists(t, m.agent.path())
	assert.Empty(t, launchd.jobs, "launchd would keep trying")

	require.NoError(t, os.WriteFile(m.agent.path(), []byte("old"), 0o600))
	_, err = m.Install(t.Context())
	assert.Error(t, err)
	b, err := os.ReadFile(m.agent.path())
	require.NoError(t, err)
	assert.Equal(t, "old", string(b))
	require.NoError(t, os.Remove(m.agent.path()))
}

// A daemon for development must not disturb the one that starts at login.
func TestManager_LeavesTheLaunchAgentOfAnotherDataDirectoryAlone(t *testing.T) {
	needsLaunchd(t)
	installed, _ := newManager(t)
	theirs, err := installed.Install(t.Context())
	require.NoError(t, err)

	m, launchd := newManager(t)
	m.agent = installed.agent
	ours, started, err := m.Start(t.Context())
	require.NoError(t, err)
	assert.True(t, started)
	assert.NotEqual(t, theirs.PID, ours.PID)
	_, err = m.Install(t.Context())
	assert.ErrorContains(t, err, "is for the data directory "+installed.dataDir)
	_, err = m.Uninstall(t.Context())
	assert.ErrorContains(t, err, "is for the data directory "+installed.dataDir)
	_, err = m.Stop(t.Context())
	require.NoError(t, err)
	assert.Empty(t, launchd.calls)

	s, err := installed.Status(t.Context())
	require.NoError(t, err)
	assert.True(t, theirs.is(s.Daemon))
}

func TestManager_LaunchAgentWithoutItsExecutable(t *testing.T) {
	needsLaunchd(t)
	m, _ := newManager(t)
	require.NoError(t, os.MkdirAll(m.agent.dir, 0o755))
	require.NoError(t, os.WriteFile(m.agent.path(), writePlist(testLabel, job{
		program: "/nowhere/ticketer", env: map[string]string{"TICKETER_DATA_DIR": m.dataDir},
	}), 0o600))
	_, _, err := m.Start(t.Context())
	assert.ErrorContains(t, err, `"ticketer daemon install" repairs it`)
}

// TestManager_MovesDataOfLaunchAgent restarts the daemon of a LaunchAgent that
// Ticketer 0.1 installed, with a Manager from before the move and a new one.
func TestManager_MovesDataOfLaunchAgent(t *testing.T) {
	needsLaunchd(t)
	m, launchd := newManager(t)
	launchd.home = t.TempDir()
	testsupport.SetHome(t, launchd.home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("TICKETER_DATA_DIR", "")
	old, err := config.OldDataDir()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(old, 0o700))
	m.dataDir = old
	install := func() {
		t.Helper()
		require.NoError(t, os.MkdirAll(m.agent.dir, 0o755))
		require.NoError(t, os.WriteFile(m.agent.path(), writePlist(testLabel, job{
			program: binary, env: map[string]string{"TICKETER_PORT": os.Getenv("TICKETER_PORT")}, stderr: stderrPath(old),
		}), 0o600))
	}

	// As 0.1 left it: a database in the old directory, and no daemon.
	t.Setenv("TICKETER_DATA_DIR", old)
	_, _, err = m.Start(t.Context())
	require.NoError(t, err)
	_, err = m.Stop(t.Context())
	require.NoError(t, err)
	t.Setenv("TICKETER_DATA_DIR", "")
	require.FileExists(t, filepath.Join(old, "ticketer.db"))
	install()
	waiting := *m // a "ticketer mcp" that runs all the time

	s, err := m.Status(t.Context())
	require.NoError(t, err)
	assert.True(t, s.Installed)
	_, err = m.Restart(t.Context())
	require.NoError(t, err)
	dir := filepath.Join(launchd.home, ".ticketer")
	assert.Equal(t, dir, m.dataDir)
	assert.FileExists(t, filepath.Join(dir, "ticketer.db"))
	assert.NoFileExists(t, filepath.Join(old, "ticketer.db"))
	assert.Equal(t, []string{"bootstrap"}, launchd.calls, "launchd runs it")
	j, err := m.agent.read()
	require.NoError(t, err)
	assert.Equal(t, stderrPath(dir), j.stderr)
	assert.Equal(t, map[string]string{"TICKETER_PORT": os.Getenv("TICKETER_PORT")}, j.env)

	d, started, err := waiting.Start(t.Context())
	require.NoError(t, err)
	assert.False(t, started)
	s, err = m.Status(t.Context())
	require.NoError(t, err)
	assert.True(t, s.Installed)
	assert.True(t, d.is(s.Daemon))
	assert.NoFileExists(t, filepath.Join(old, "ticketer.db"))
}
