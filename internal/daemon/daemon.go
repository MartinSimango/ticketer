// Package daemon starts, stops and finds the background daemon. The CLI, the
// MCP bridge and the desktop app use it; it prints nothing.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// Service is what /health calls this program.
const Service = "ticketer"

// maxStderr is when to empty the file with the daemon's stderr. Only fatal
// errors go there.
const maxStderr = 1 << 20

// Manager controls the daemon of one data directory.
type Manager struct {
	dataDir      string
	executable   string
	startTimeout time.Duration
	stopTimeout  time.Duration
	agent        *launchAgent // nil where there is no launchd
	tempDirs     []string     // where executables don't stay
}

// New returns a Manager for the daemon with the given data directory, usually
// config.DataDir(). It starts the running executable, which must be ticketer.
func New(dataDir string) (*Manager, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding the ticketer executable: %w", err)
	}
	m := &Manager{
		dataDir:      dataDir,
		executable:   exe,
		startTimeout: 30 * time.Second,
		stopTimeout:  15 * time.Second, // serve allows itself about 10
		tempDirs:     passingDirs(),
	}
	m.agent, err = systemAgent()
	return m, err
}

// Status describes the daemon.
type Status struct {
	Daemon    *Instance   // nil when it is stopped
	Health    *api.Health // nil when it is stopped or doesn't answer
	DataDir   string
	LogPath   string
	Installed bool // starts at login
	// OtherProgram is whether another copy of ticketer starts at login. Then
	// Start and Restart run that one, and Install changes it to this one.
	OtherProgram bool
}

// Status looks at the daemon without changing anything.
func (m *Manager) Status(ctx context.Context) (Status, error) {
	s := Status{DataDir: m.dataDir, LogPath: m.logPath()}
	agent, _ := m.installedAgent()
	if s.Installed = agent != nil; s.Installed {
		j, err := agent.read()
		s.OtherProgram = err == nil && j != nil && !samePath(j.program, m.executable)
	}
	var err error
	if s.Daemon, err = m.serving(); err == nil && s.Daemon != nil {
		s.Health = health(ctx, *s.Daemon)
	}
	return s, err
}

// Start makes sure the daemon runs, and returns once it answers. started is
// false if it ran already. Several processes can call it at once.
func (m *Manager) Start(ctx context.Context) (daemon *Instance, started bool, err error) {
	unlock, err := m.lock(ctx)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	return m.start(ctx)
}

// Stop stops the daemon, and returns once it is gone. It returns the daemon
// it stopped, or nil if there was none.
func (m *Manager) Stop(ctx context.Context) (*Instance, error) {
	if _, err := os.Stat(m.dataDir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	unlock, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return m.stop(ctx)
}

// Restart stops the daemon if it runs, and starts it.
func (m *Manager) Restart(ctx context.Context) (*Instance, error) {
	unlock, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if _, err := m.stop(ctx); err != nil {
		return nil, err
	}
	daemon, _, err := m.start(ctx)
	return daemon, err
}

// lock waits for other processes that are starting or stopping the daemon.
func (m *Manager) lock(ctx context.Context) (unlock func(), err error) {
	if err := os.MkdirAll(m.dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the data directory: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(m.dataDir, lifecycleFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		locked, err := flock(f, true)
		if locked {
			return func() { _ = f.Close() }, nil
		}
		if err == nil {
			err = pause(ctx)
		}
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("waiting for another ticketer command: %w", err)
		}
	}
}

func (m *Manager) start(ctx context.Context) (*Instance, bool, error) {
	wait, cancel := context.WithTimeout(ctx, m.startTimeout)
	defer cancel()

	// A daemon that doesn't answer may be starting or stopping.
	for {
		d, err := m.serving()
		if err != nil {
			return nil, false, err
		}
		if d == nil {
			moved, err := m.followData()
			if err != nil {
				return nil, false, err
			}
			if moved {
				continue // a daemon may already run there
			}
			break
		}
		if health(wait, *d) != nil {
			return d, false, nil
		}
		if pause(wait) != nil {
			return nil, false, m.unanswered(ctx, d)
		}
	}

	agent, err := m.installedAgent()
	if err != nil {
		return nil, false, err
	}
	stderr, before, err := m.openStderr()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = stderr.Close() }()

	var failed func() bool
	if agent != nil {
		err = agent.start(wait)
		// launchd doesn't say when the daemon exits, but it explains why.
		failed = func() bool { return m.stderrSince(before) != "" }
	} else {
		var exited <-chan struct{}
		exited, err = m.launch(stderr)
		failed = func() bool {
			select {
			case <-exited:
				return true
			default:
				return false
			}
		}
	}
	if err != nil {
		return nil, false, fmt.Errorf("can't start the daemon: %w", err)
	}

	for {
		gone := failed() // before looking who has the lock, which it had if it ran
		d, err := m.serving()
		if err != nil {
			return nil, false, err
		}
		// This can be a "ticketer serve" that was faster, which is fine.
		if d != nil && health(wait, *d) != nil {
			return d, true, nil
		}
		if d == nil && gone {
			m.giveUp(agent)
			reason := m.stderrSince(before)
			if reason == "" {
				reason = "it exited without saying why"
			}
			return nil, false, fmt.Errorf("the daemon didn't start: %s\nLog: %s", reason, m.logPath())
		}
		if pause(wait) != nil {
			if d == nil {
				m.giveUp(agent)
			}
			return nil, false, m.unanswered(ctx, d)
		}
	}
}

// giveUp unloads a job that doesn't get the daemon running. launchd would try
// again every 10 seconds.
func (m *Manager) giveUp(agent *launchAgent) {
	if agent == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.stopTimeout)
	defer cancel()
	_ = agent.stop(ctx) // the failure to start is what matters
}

// unanswered explains why waiting for a start ended.
func (m *Manager) unanswered(ctx context.Context, d *Instance) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("waiting for the daemon: %w", err)
	}
	who := "the daemon"
	if d != nil {
		who = fmt.Sprintf("the daemon (pid %d, %s)", d.PID, d.URL)
	}
	return fmt.Errorf("%s didn't answer within %s\nLog: %s", who, m.startTimeout, m.logPath())
}

func (m *Manager) stop(ctx context.Context) (*Instance, error) {
	d, err := m.serving()
	if err != nil {
		return nil, err
	}
	agent, err := m.installedAgent()
	if err != nil {
		return nil, err
	}
	wait, cancel := context.WithTimeout(ctx, m.stopTimeout)
	defer cancel()
	if agent != nil {
		if err := agent.stop(wait); err != nil {
			return nil, fmt.Errorf("can't stop the daemon: %w\nLog: %s", err, m.logPath())
		}
	}
	if d == nil {
		return nil, nil
	}

	process := openProcess(d.PID)
	defer process.close()
	signalled := false
	for {
		now, err := m.serving()
		if err != nil {
			return nil, err
		}
		if !d.is(now) {
			process.wait(wait)
			return d, nil
		}
		// The lock is held, so the pid is the daemon's.
		if !signalled {
			if err := d.RequestStop(); err != nil {
				return nil, fmt.Errorf("can't stop the daemon (pid %d): %w", d.PID, err)
			}
			signalled = true
		}
		if pause(wait) != nil {
			if err := ctx.Err(); err != nil {
				return nil, fmt.Errorf("waiting for the daemon to stop: %w", err)
			}
			return nil, fmt.Errorf("the daemon (pid %d) didn't stop within %s\nLog: %s", d.PID, m.stopTimeout, m.logPath())
		}
	}
}

// serving is the running daemon, or nil.
func (m *Manager) serving() (*Instance, error) {
	i, err := Current(m.dataDir)
	if err != nil || i == nil || i.Command != CommandServe {
		return nil, err
	}
	return i, nil
}

// launch runs the daemon so that it outlives this process and its terminal.
// exited is closed when it exits.
func (m *Manager) launch(stderr *os.File) (exited <-chan struct{}, err error) {
	env, err := environment()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(m.executable, "serve")
	cmd.Env = os.Environ()
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+m.dataDir)
	cmd.Stderr = stderr
	if cmd, err = startDetached(cmd); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = cmd.Wait()
	}()
	return done, nil
}

// environment is Ticketer's part of the environment. The daemon runs in
// another directory, so its paths are made absolute.
func environment() (map[string]string, error) {
	env := make(map[string]string)
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(k, "TICKETER_") || v == "" {
			continue
		}
		if k == "TICKETER_DATA_DIR" || k == "TICKETER_CONFIG_DIR" || k == config.EnvVar(config.FieldDatabasePath) {
			abs, err := filepath.Abs(v)
			if err != nil {
				return nil, fmt.Errorf("resolving %s: %w", k, err)
			}
			v = abs
		}
		env[k] = v
	}
	return env, nil
}

func (m *Manager) logPath() string { return config.Config{DataDir: m.dataDir}.LogPath() }

func (m *Manager) stderrPath() string { return stderrPath(m.dataDir) }

func stderrPath(dataDir string) string {
	return filepath.Join(filepath.Dir(config.Config{DataDir: dataDir}.LogPath()), "stderr.log")
}

// openStderr opens the file for the daemon's stderr, and returns its size.
func (m *Manager) openStderr() (*os.File, int64, error) {
	path := m.stderrPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, 0, fmt.Errorf("creating the log directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, 0, fmt.Errorf("opening the log file: %w", err)
	}
	info, err := f.Stat()
	if err == nil && info.Size() > maxStderr {
		if err = os.Truncate(path, 0); err == nil {
			return f, 0, nil
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, 0, fmt.Errorf("opening the log file: %w", err)
	}
	return f, info.Size(), nil
}

// stderrSince is what the daemon wrote to stderr after the first offset bytes.
func (m *Manager) stderrSince(offset int64) string {
	f, err := os.Open(m.stderrPath())
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	b, _ := io.ReadAll(io.NewSectionReader(f, offset, 4096))
	return strings.TrimPrefix(strings.TrimSpace(string(b)), "ticketer: ")
}

var client = &http.Client{
	Timeout:   2 * time.Second,
	Transport: &http.Transport{DisableKeepAlives: true}, // and no proxy
}

// health asks the daemon for its health. It is nil if there is no answer, or
// if it comes from another program or another daemon.
func health(ctx context.Context, d Instance) *api.Health {
	if h := HealthAt(ctx, d.URL); h != nil && h.Pid == d.PID {
		return h
	}
	return nil
}

// HealthAt is the health of whichever Ticketer answers at url, also one with
// another data directory. It is nil if none does.
func HealthAt(ctx context.Context, url string) *api.Health {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/health", nil)
	if err != nil {
		return nil
	}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = res.Body.Close() }()
	var h api.Health
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&h) != nil {
		return nil
	}
	if h.Service != Service {
		return nil
	}
	return &h
}

// pause waits a moment, or returns ctx's error.
func pause(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(pollInterval):
		return nil
	}
}
