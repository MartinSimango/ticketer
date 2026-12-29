package daemon

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/MartinSimango/ticketer/internal/config"
)

// label names the LaunchAgent. Test builds change it with -ldflags -X, so that
// they can't touch the user's.
var label = "com.ticketer.daemon"

// ErrNoLaunchd is returned by Install and Uninstall outside macOS.
var ErrNoLaunchd = errors.New("starting at login is only supported on macOS")

// launchAgent is the launchd job that starts the daemon at login.
//
// It is loaded only while the daemon should run: stopping the daemon unloads
// it until the next login or start. That also ends launchd's attempts to
// restart a daemon that keeps failing.
type launchAgent struct {
	label     string
	dir       string // ~/Library/LaunchAgents
	domain    string // gui/<uid>
	launchctl func(ctx context.Context, args ...string) error
}

// systemAgent is the user's LaunchAgent, or nil outside macOS.
func systemAgent() (*launchAgent, error) {
	if runtime.GOOS != "darwin" {
		return nil, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("finding the home directory: %w", err)
	}
	return &launchAgent{
		label:     label,
		dir:       filepath.Join(home, "Library", "LaunchAgents"),
		domain:    fmt.Sprintf("gui/%d", os.Getuid()),
		launchctl: launchctl,
	}, nil
}

func launchctl(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (a *launchAgent) path() string   { return filepath.Join(a.dir, a.label+".plist") }
func (a *launchAgent) target() string { return a.domain + "/" + a.label }

// job is what the LaunchAgent runs.
type job struct {
	program string
	env     map[string]string
	stderr  string
}

// read returns the installed job, or nil if there is none.
func (a *launchAgent) read() (*job, error) {
	b, err := os.ReadFile(a.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		var j *job
		if j, err = parsePlist(b); err == nil {
			return j, nil
		}
	}
	return nil, fmt.Errorf(`can't read the LaunchAgent %s, "ticketer daemon install" replaces it: %w`, a.path(), err)
}

// dataDir is the data directory of the job's daemon.
func (j *job) dataDir() (string, error) {
	if dir := j.env["TICKETER_DATA_DIR"]; dir != "" {
		return dir, nil
	}
	return config.DefaultDataDir()
}

func (a *launchAgent) loaded(ctx context.Context) (bool, error) {
	err := a.launchctl(ctx, "print", a.target())
	var exit *exec.ExitError
	if errors.As(err, &exit) && ctx.Err() == nil {
		return false, nil
	}
	return err == nil, err
}

// start loads the job, which runs it. It doesn't wait for the daemon.
func (a *launchAgent) start(ctx context.Context) error {
	j, err := a.read()
	if err != nil {
		return err
	}
	if j == nil {
		return fmt.Errorf("%s is gone", a.path())
	}
	if _, err := os.Stat(j.program); err != nil {
		return fmt.Errorf(`the LaunchAgent can't run ticketer, "ticketer daemon install" repairs it: %w`, err)
	}
	// The job is still loaded if the daemon crashed. "launchctl kickstart"
	// would wait up to 10 seconds then; loading it again doesn't.
	if err := a.stop(ctx); err != nil {
		return err
	}
	return a.launchctl(ctx, "bootstrap", a.domain, a.path())
}

// stop unloads the job, which sends the daemon SIGTERM, and waits until it is
// gone. It does nothing if the job isn't loaded.
func (a *launchAgent) stop(ctx context.Context) error {
	loaded, err := a.loaded(ctx)
	if err != nil || !loaded {
		return err
	}
	// This can fail with "Operation now in progress" and still work.
	bootout := a.launchctl(ctx, "bootout", a.target())
	for {
		loaded, err := a.loaded(ctx)
		if err == nil && !loaded {
			return nil
		}
		if err := pause(ctx); err != nil {
			return errors.Join(fmt.Errorf("launchd didn't stop it: %w", err), bootout)
		}
	}
}

// installedAgent is the LaunchAgent if it runs this Manager's daemon, and nil
// if it isn't installed or belongs to another data directory.
func (m *Manager) installedAgent() (*launchAgent, error) {
	if m.agent == nil {
		return nil, nil
	}
	j, err := m.agent.read()
	if err != nil || j == nil {
		return nil, err
	}
	dir, err := j.dataDir()
	if err != nil || !sameDir(dir, m.dataDir) {
		return nil, err
	}
	return m.agent, nil
}

func sameDir(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// checkOwner refuses to change the LaunchAgent of another data directory. One
// that can't be read is nobody's.
func (m *Manager) checkOwner() error {
	j, err := m.agent.read()
	if err != nil || j == nil {
		return nil
	}
	dir, err := j.dataDir()
	if err != nil {
		return err
	}
	if !sameDir(dir, m.dataDir) {
		return fmt.Errorf("the LaunchAgent %s is for the data directory %s, not %s. Set TICKETER_DATA_DIR to that one to uninstall it",
			m.agent.path(), dir, m.dataDir)
	}
	return nil
}

// Install makes the daemon start at login, with the TICKETER_* variables set
// now, and (re)starts it. If that fails, the LaunchAgent is as it was before.
func (m *Manager) Install(ctx context.Context) (*Instance, error) {
	if m.agent == nil {
		return nil, ErrNoLaunchd
	}
	if m.Temporary() {
		return nil, fmt.Errorf("%s is a temporary file, or on a disk image. Put it where it can stay, and install it from there", m.executable)
	}
	env, err := environment()
	if err != nil {
		return nil, err
	}
	if dir, err := (&job{env: env}).dataDir(); err != nil || !sameDir(dir, m.dataDir) {
		env["TICKETER_DATA_DIR"] = m.dataDir
	}
	unlock, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := m.checkOwner(); err != nil {
		return nil, err
	}

	path := m.agent.path()
	before, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(m.agent.dir, 0o755); err != nil {
		return nil, err
	}
	plist := writePlist(m.agent.label, job{program: m.executable, env: env, stderr: m.stderrPath()})
	if err := os.WriteFile(path, plist, 0o644); err != nil {
		return nil, fmt.Errorf("writing the LaunchAgent: %w", err)
	}
	_, err = m.stop(ctx)
	if err == nil {
		var daemon *Instance
		if daemon, _, err = m.start(ctx); err == nil {
			return daemon, nil
		}
	}

	// ctx may be what ended the start.
	undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.stopTimeout)
	defer cancel()
	undoErr := m.agent.stop(undo)
	if before == nil {
		undoErr = errors.Join(undoErr, os.Remove(path))
	} else {
		undoErr = errors.Join(undoErr, os.WriteFile(path, before, 0o644))
	}
	return nil, errors.Join(err, undoErr)
}

// Uninstall removes the LaunchAgent, which stops the daemon if launchd runs
// it. It reports false if there was none.
func (m *Manager) Uninstall(ctx context.Context) (bool, error) {
	if m.agent == nil {
		return false, ErrNoLaunchd
	}
	if _, err := os.Stat(m.agent.path()); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err := m.checkOwner(); err != nil {
		return false, err
	}
	unlock, err := m.lock(ctx)
	if err != nil {
		return false, err
	}
	defer unlock()
	wait, cancel := context.WithTimeout(ctx, m.stopTimeout)
	defer cancel()
	if err := m.agent.stop(wait); err != nil {
		return false, err
	}
	if err := os.Remove(m.agent.path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("removing the LaunchAgent: %w", err)
	}
	return true, nil
}

// Temporary reports whether this executable is likely to disappear, so that
// nothing should be set up to run it later. It is if "go run" built it, or if
// the app was opened from its disk image. macOS also runs a downloaded app
// from a temporary read-only copy until someone moves it.
func (m *Manager) Temporary() bool {
	return m.temporary(m.executable) || runtime.GOOS == "darwin" && readOnly(m.executable)
}

// readOnly reports whether a file is on a read-only volume.
func readOnly(path string) bool {
	const rdonly = 1 // MNT_RDONLY, which the syscall package lacks
	var fs syscall.Statfs_t
	return syscall.Statfs(path, &fs) == nil && fs.Flags&rdonly != 0
}

func (m *Manager) temporary(exe string) bool {
	paths := []string{exe}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		paths = append(paths, resolved)
	}
	for _, p := range paths {
		for part := range strings.SplitSeq(p, string(filepath.Separator)) {
			if strings.HasPrefix(part, "go-build") {
				return true
			}
		}
		for _, dir := range m.tempDirs {
			if rel, err := filepath.Rel(dir, p); err == nil && filepath.IsLocal(rel) {
				return true
			}
		}
	}
	return false
}

// writePlist renders the LaunchAgent. KeepAlive restarts the daemon unless it
// exits with status 0, as it does when it is told to stop. ExitTimeOut, in
// seconds, is more than serve allows itself and less than stopTimeout.
func writePlist(label string, j job) []byte {
	var b strings.Builder
	str := func(indent, tag, s string) {
		b.WriteString(indent + "<" + tag + ">")
		_ = xml.EscapeText(&b, []byte(s)) // a strings.Builder doesn't fail
		b.WriteString("</" + tag + ">\n")
	}
	b.WriteString(xml.Header + `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
`)
	str("\t", "string", label)
	b.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	str("\t\t", "string", j.program)
	str("\t\t", "string", "serve")
	b.WriteString("\t</array>\n")
	if len(j.env) > 0 {
		b.WriteString("\t<key>EnvironmentVariables</key>\n\t<dict>\n")
		for _, k := range slices.Sorted(maps.Keys(j.env)) {
			str("\t\t", "key", k)
			str("\t\t", "string", j.env[k])
		}
		b.WriteString("\t</dict>\n")
	}
	b.WriteString(`	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ExitTimeOut</key>
	<integer>12</integer>
	<key>StandardErrorPath</key>
`)
	str("\t", "string", j.stderr)
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String())
}

// element is any XML element. In a plist's dict, keys and values alternate.
type element struct {
	Text     string    `xml:",chardata"`
	Children []element `xml:",any"`
}

func (e element) get(key string) element {
	for i := 0; i+1 < len(e.Children); i += 2 {
		if e.Children[i].Text == key {
			return e.Children[i+1]
		}
	}
	return element{}
}

// parsePlist reads what writePlist wrote.
func parsePlist(b []byte) (*job, error) {
	var plist element
	if err := xml.Unmarshal(b, &plist); err != nil {
		return nil, err
	}
	if len(plist.Children) != 1 {
		return nil, errors.New("it isn't a property list")
	}
	dict := plist.Children[0]
	args := dict.get("ProgramArguments").Children
	if len(args) == 0 {
		return nil, errors.New("it has no ProgramArguments")
	}
	j := &job{program: args[0].Text, env: map[string]string{}, stderr: dict.get("StandardErrorPath").Text}
	vars := dict.get("EnvironmentVariables").Children
	for i := 0; i+1 < len(vars); i += 2 {
		j.env[vars[i].Text] = vars[i+1].Text
	}
	return j, nil
}
