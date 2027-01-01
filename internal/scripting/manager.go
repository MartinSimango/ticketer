// Package scripting runs the user's plugins: Lua scripts in the config
// directory, each in a sandbox of its own. The Manager finds them, checks what
// the user allowed them, and loads, reloads and stops them. An API gives them
// something to call.
//
// The files with automation rules are run in the same way, by a Manager of
// their own, and are called plugins here too. See Kind.
//
// docs/lua.md describes it to those who write plugins.
package scripting

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MartinSimango/ticketer/internal/scripting/luavm"
)

// stopTimeout is how long Stop waits, from the moment the context given to
// Start ends. It is less than the server and the event dispatcher get.
const stopTimeout = 4 * time.Second

// State is what a plugin is doing.
type State string

const (
	// StateRunning is a plugin that is loaded.
	StateRunning State = "running"
	// StateDisabled is one that the user hasn't enabled.
	StateDisabled State = "disabled"
	// StateNeedsPermission is one that the user enabled, but that asks for more
	// than was granted, or is another file than the one that was enabled.
	StateNeedsPermission State = "needs_permission"
	// StateFailed is one that couldn't be loaded, or that failed too often.
	StateFailed State = "failed"
	// StateNotLoaded is one that may run, and will after a reload.
	StateNotLoaded State = "not_loaded"
)

// Status describes a plugin.
type Status struct {
	Name string
	// Description is what the file says about itself, in one line, or empty.
	Description string
	// File is the script, from the config directory.
	File string
	// BuiltIn says that it comes with Ticketer.
	BuiltIn bool
	State   State
	// Permissions is what the file asks for now.
	Permissions []string
	// Granted is what the user granted when they last enabled it.
	Granted []string
	// Error is the last thing that went wrong since the plugin was loaded, also
	// if it is still running.
	Error string
	// ErrorAt is zero if the error is a mistake in the file as it is now.
	ErrorAt time.Time
}

var (
	// ErrNotFound means that there is no plugin with that name.
	ErrNotFound = errors.New("there is no such plugin")
	// ErrStopping means that the daemon is about to end.
	ErrStopping = errors.New("the daemon is stopping")
)

// FileError means that a file has a mistake: a plugin's script, or the one with
// the grants. The message is for the user, who has to correct it.
type FileError struct{ Err error }

func (e *FileError) Error() string { return e.Err.Error() }
func (e *FileError) Unwrap() error { return e.Err }

// PermissionsChangedError means that the plugin doesn't ask for the permissions
// that the user was shown.
type PermissionsChangedError struct {
	kind        Kind
	Name        string
	Permissions []string // what it asks for now
}

func (e *PermissionsChangedError) Error() string {
	asks := "no permissions"
	if len(e.Permissions) > 0 {
		asks = strings.Join(e.Permissions, ", ")
	}
	return fmt.Sprintf("the %s %q asks for other permissions than you were shown. It asks for %s", e.kind.noun, e.Name, asks)
}

// Options configure a Manager.
type Options struct {
	// Kind is what it runs: Plugins by default, or Automations.
	Kind Kind
	// Dir is the config directory. It is only read, and need not exist.
	Dir string
	// BuiltIn has the plugins that come with Ticketer, if any, each in a file.
	BuiltIn fs.FS
	// GrantsPath is the file with the user's decisions. Plugins can't reach it.
	GrantsPath string
	// APIs give plugins their functions.
	APIs []API
	// Limits bound each plugin.
	Limits Limits
	// Forget, if set, is called when what a plugin has left to do is no longer
	// wanted: it was disabled, its file is gone, or it is about to be enabled
	// after that. The plugin isn't running then.
	Forget func(ctx context.Context, name string) error
}

// Manager runs the plugins.
type Manager struct {
	opts Options

	ctx     context.Context
	cancel  context.CancelFunc
	stopped chan struct{}

	// changing holds a token while plugins are loaded and stopped, so there is
	// one change at a time. Unlike with a mutex, waiting for it can be ended.
	changing chan struct{}

	// scripts holds a token for each script that Run runs.
	scripts chan struct{}

	mu         sync.Mutex // guards the rest; never held while a plugin runs
	entries    map[string]*entry
	closed     bool
	background sync.WaitGroup
}

// entry is what the manager knows about a plugin, by file.
type entry struct {
	name    string
	version *Plugin // nil if it isn't running
	message string
	at      time.Time
}

func (e *entry) fail(message string) { e.message, e.at = message, time.Now() }

// NewManager returns a Manager that has loaded nothing yet.
func NewManager(opts Options) *Manager {
	opts.Limits = opts.Limits.withDefaults()
	if opts.Kind.noun == "" {
		opts.Kind = Plugins
	}
	if opts.Forget == nil {
		opts.Forget = func(context.Context, string) error { return nil }
	}
	return &Manager{opts: opts, stopped: make(chan struct{}), changing: make(chan struct{}, 1), scripts: make(chan struct{}, maxScripts), entries: map[string]*entry{}}
}

// Start loads the enabled plugins in the background, and keeps them until ctx
// is done or Stop is called. A plugin that doesn't load holds up nothing.
func (m *Manager) Start(ctx context.Context) {
	m.ctx, m.cancel = context.WithCancel(ctx)
	m.changing <- struct{}{} // so that other changes come after this one
	m.inBackground(func() {
		defer func() { <-m.changing }()
		if err := m.reload(); err != nil && m.ctx.Err() == nil {
			slog.Error("can't load the "+m.opts.Kind.noun+"s", "error", err)
		}
	})
	go func() {
		defer close(m.stopped)
		<-m.ctx.Done()
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			m.shutDown()
		}()
		select {
		case <-finished:
		case <-time.After(stopTimeout):
			slog.Warn(m.opts.Kind.one() + " didn't stop in time")
		}
	}()
}

// Stop stops all plugins and waits for them, but not for long: a script that
// can't be interrupted is left behind.
func (m *Manager) Stop() {
	m.cancel()
	<-m.stopped
}

func (m *Manager) shutDown() {
	m.mu.Lock()
	m.closed = true
	var running []*Plugin
	for _, e := range m.entries {
		if e.version != nil {
			running = append(running, e.version)
		}
	}
	m.mu.Unlock()
	for _, p := range running {
		p.cancel()
	}
	m.background.Wait()
	m.changing <- struct{}{} // and keep it
	m.mu.Lock()
	entries := m.entries
	m.entries = map[string]*entry{}
	m.mu.Unlock()
	var stopping sync.WaitGroup
	for _, e := range entries {
		if e.version != nil {
			stopping.Go(func() {
				e.version.cancel()
				e.version.stop()
			})
		}
	}
	stopping.Wait()
}

// inBackground runs fn in a goroutine that shutDown waits for.
func (m *Manager) inBackground(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		m.background.Go(fn)
	}
}

// Changing reports whether plugins are being loaded or stopped right now, so
// that some may be missing.
func (m *Manager) Changing() bool { return len(m.changing) > 0 }

// Settled waits until no plugins are being loaded or stopped.
func (m *Manager) Settled(ctx context.Context) error {
	done, err := m.change(ctx)
	if err == nil {
		done()
	}
	return err
}

// change waits for its turn to change something. If there is no error, done
// must be called.
func (m *Manager) change(ctx context.Context) (done func(), err error) {
	select {
	case m.changing <- struct{}{}:
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	case <-m.ctx.Done():
		return nil, ErrStopping
	}
	if m.ctx.Err() != nil {
		<-m.changing
		return nil, ErrStopping
	}
	return func() { <-m.changing }, nil
}

// Reload loads all plugins again, as their files are now, and stops those
// whose files are gone. A plugin that fails to load keeps running as it was;
// its status has the error. The returned error is about all of them, and means
// that nothing changed.
func (m *Manager) Reload(ctx context.Context) error {
	done, err := m.change(ctx)
	if err != nil {
		return err
	}
	defer done()
	return m.reload()
}

// reload does what Reload says. m.changing must be held.
func (m *Manager) reload() error {
	files, grants, err := m.look()
	if err != nil {
		return err
	}
	for file, e := range m.snapshot() { // first, since others may take over their actions
		if !slices.ContainsFunc(files, func(f found) bool { return f.file == file }) {
			m.gone(file, e.name)
		}
	}
	m.load(grants, files)
	return nil
}

// gone stops a plugin whose file is no longer there.
func (m *Manager) gone(file, name string) {
	m.remove(file, false)
	if err := m.opts.Forget(m.ctx, name); err != nil && m.ctx.Err() == nil {
		slog.Error("can't clean up after "+m.opts.Kind.one(), m.opts.Kind.noun, name, "error", err)
	}
}

// ReloadPlugin is Reload for one plugin.
func (m *Manager) ReloadPlugin(ctx context.Context, name string) (Status, error) {
	done, err := m.change(ctx)
	if err != nil {
		return Status{}, err
	}
	defer done()
	files, grants, err := m.look()
	if err != nil {
		return Status{}, err
	}
	f, ok := byName(files, name)
	if !ok {
		for file, e := range m.snapshot() {
			if e.name == name {
				m.gone(file, name)
			}
		}
		return Status{}, ErrNotFound
	}
	m.load(grants, []found{f})
	return m.status(f, grants), nil
}

// Enable grants a plugin the permissions, and loads it. They must be exactly
// those that the plugin asks for, which the user has seen: otherwise the error
// is a *PermissionsChangedError. Whether it then runs is in its status.
func (m *Manager) Enable(ctx context.Context, name string, permissions []string) (Status, error) {
	permissions, err := m.opts.Kind.NormalizePermissions(permissions)
	if err != nil {
		return Status{}, err
	}
	done, err := m.change(ctx)
	if err != nil {
		return Status{}, err
	}
	defer done()
	files, grants, err := m.look()
	if err != nil {
		return Status{}, err
	}
	f, ok := byName(files, name)
	if !ok {
		return Status{}, ErrNotFound
	}
	if f.err != nil {
		return Status{}, &FileError{f.err}
	}
	if !slices.Equal(permissions, f.permissions) {
		return Status{}, &PermissionsChangedError{m.opts.Kind, f.name, f.permissions}
	}
	if !grants[name].Enabled || grants[name].File != f.file {
		m.remove(f.file, true) // in case the file with the grants was edited
		if err := m.opts.Forget(m.ctx, name); err != nil {
			return Status{}, err
		}
	}
	grants[name] = grant{Enabled: true, File: f.file, Permissions: permissions, GrantedAt: time.Now().UTC()}
	if err := m.opts.Kind.writeGrants(m.opts.GrantsPath, grants); err != nil {
		return Status{}, err
	}
	slog.Info(m.opts.Kind.noun+" enabled", m.opts.Kind.noun, name, "permissions", permissions)
	m.load(grants, []found{f})
	return m.status(f, grants), nil
}

// Disable stops a plugin at once, and keeps it from being loaded until it is
// enabled again.
func (m *Manager) Disable(ctx context.Context, name string) error {
	done, err := m.change(ctx)
	if err != nil {
		return err
	}
	defer done()
	files, grants, lookErr := m.look()
	f, known := byName(files, name)
	names := []string{name}
	for file, e := range m.snapshot() {
		if e.name == name || known && file == f.file { // it may have changed its name
			known = true
			names = append(names, e.name)
			m.remove(file, true)
		}
	}
	if lookErr != nil {
		return lookErr // but it is stopped
	}
	changed := false
	for _, name := range names {
		if known {
			// Before the grants: if the daemon ends in between, it is as if
			// nobody had disabled it, and not as if it had been away.
			if err := m.opts.Forget(m.ctx, name); err != nil {
				return err
			}
		}
		if g, ok := grants[name]; ok {
			known, changed = true, changed || g.Enabled
			g.Enabled = false
			grants[name] = g
		}
	}
	if !known {
		return ErrNotFound
	}
	if changed {
		if err := m.opts.Kind.writeGrants(m.opts.GrantsPath, grants); err != nil {
			return err
		}
	}
	slog.Info(m.opts.Kind.noun+" disabled", m.opts.Kind.noun, name)
	return nil
}

// Get returns the plugin with a name, as List does.
func (m *Manager) Get(name string) (Status, error) {
	files, grants, err := m.look()
	if err != nil {
		return Status{}, err
	}
	f, ok := byName(files, name)
	if !ok {
		return Status{}, ErrNotFound
	}
	return m.status(f, grants), nil
}

// List returns the plugins there are, sorted by name. It reads their files
// again, but runs nothing.
func (m *Manager) List() ([]Status, error) {
	files, grants, err := m.look()
	if err != nil {
		return nil, err
	}
	for file, e := range m.snapshot() { // running, but its file is gone
		if e.version != nil && !slices.ContainsFunc(files, func(f found) bool { return f.file == file }) {
			files = append(files, found{kind: m.opts.Kind, file: file, builtIn: strings.HasPrefix(file, builtInDir+"/"), name: e.name, permissions: e.version.permissions})
		}
	}
	out := make([]Status, 0, len(files))
	for _, f := range files {
		out = append(out, m.status(f, grants))
	}
	slices.SortFunc(out, func(a, b Status) int {
		return strings.Compare(a.Name+"\x00"+a.File, b.Name+"\x00"+b.File)
	})
	return out, nil
}

func (m *Manager) status(f found, grants map[string]grant) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.entries[f.file]
	if e == nil {
		e = &entry{}
	}
	g := grants[f.name]
	s := Status{
		Name: f.name, Description: f.description, File: f.file, BuiltIn: f.builtIn, Permissions: slices.Clone(f.permissions), Granted: slices.Clone(g.Permissions),
		Error: e.message, ErrorAt: e.at,
	}
	switch {
	case e.version != nil:
		s.State = StateRunning
	case f.err != nil:
		s.State, s.Error, s.ErrorAt = StateFailed, f.err.Error(), time.Time{}
	case !g.Enabled:
		s.State = StateDisabled
	case !g.allows(f):
		s.State = StateNeedsPermission
	case e.message != "":
		s.State = StateFailed
	default:
		s.State = StateNotLoaded
	}
	return s
}

// look finds the plugins and what the user decided about them. One whose file
// can't be read or understood, but that is running, keeps the name it runs
// under.
func (m *Manager) look() ([]found, map[string]grant, error) {
	files, err := m.opts.Kind.scan(m.opts.Dir, m.opts.BuiltIn)
	if err != nil {
		return nil, nil, err
	}
	grants, err := m.opts.Kind.readGrants(m.opts.GrantsPath)
	if err != nil {
		return nil, nil, &FileError{err}
	}
	entries := m.snapshot()
	for i, f := range files {
		if e := entries[f.file]; f.err != nil && e.version != nil {
			files[i].name = e.name
		}
	}

	// A name is for one file: the one the user enabled under it, or else the
	// first.
	owner := map[string]string{}
	for _, f := range files {
		if owner[f.name] == "" || grants[f.name].File == f.file {
			owner[f.name] = f.file
		}
	}
	for i, f := range files {
		if owner[f.name] != f.file {
			files[i].duplicate = true
			files[i].err = fmt.Errorf("%s: the name %q is already used by %s", f.file, f.name, owner[f.name])
		}
	}
	return files, grants, nil
}

func (m *Manager) snapshot() map[string]entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]entry, len(m.entries))
	for file, e := range m.entries {
		out[file] = *e
	}
	return out
}

func byName(files []found, name string) (found, bool) {
	i := slices.IndexFunc(files, func(f found) bool { return f.name == name && !f.duplicate })
	if i < 0 {
		return found{}, false
	}
	return files[i], true
}

// load brings plugins up to date with their files: it loads those that may
// run, and stops those that may not. m.changing must be held.
func (m *Manager) load(grants map[string]grant, files []found) {
	var allowed []found
	for _, f := range files {
		switch {
		case f.err != nil:
			m.loadFailed(f, f.err)
		case !grants[f.name].allows(f):
			m.remove(f.file, true)
		default:
			allowed = append(allowed, f)
		}
	}
	if len(allowed) == 0 {
		return
	}
	// If two want the same action, the one that was enabled first gets it, now
	// and after each start of the daemon.
	slices.SortStableFunc(allowed, func(a, b found) int { return grants[a.name].GrantedAt.Compare(grants[b.name].GrantedAt) })
	settings, err := m.loadConfig()
	if err != nil {
		for _, f := range allowed {
			m.loadFailed(f, err)
		}
		return
	}
	// At the same time, so that a slow one doesn't hold up the others.
	versions := make([]*Plugin, len(allowed))
	var loading sync.WaitGroup
	for i, f := range allowed {
		loading.Go(func() {
			p, err := m.loadVersion(f, settings[f.name])
			if err != nil {
				m.loadFailed(f, err)
				return
			}
			versions[i] = p
		})
	}
	loading.Wait()
	// A version may have to wait for another one: an action moves from one
	// plugin to another when the first is replaced.
	for again := true; again; {
		again = false
		for i, p := range versions {
			if p != nil && p.ready() == nil {
				m.replace(allowed[i], p)
				versions[i], again = nil, true
			}
		}
	}
	for i, p := range versions {
		if p != nil {
			m.loadFailed(allowed[i], fmt.Errorf("%s: %w", allowed[i].file, p.ready()))
			p.cancel()
			p.stop()
		}
	}
}

func (m *Manager) loadFailed(f found, err error) {
	if m.ctx.Err() != nil {
		return // stopping, not failing
	}
	m.logFailure("can't load "+m.opts.Kind.one(), f.name, err.Error())
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.entries[f.file]
	if e == nil {
		e = &entry{name: f.name}
		m.entries[f.file] = e
	}
	e.fail(err.Error())
}

// logFailure logs what is wrong with a plugin. Its status has it too.
func (m *Manager) logFailure(what, name, message string) {
	log := slog.With(m.opts.Kind.noun, name)
	if !m.opts.Kind.quiet {
		log = log.With("error", message)
	}
	log.Error(what)
}

// loadVersion runs a plugin's script. Nothing calls the plugin yet.
func (m *Manager) loadVersion(f found, settings map[string]any) (*Plugin, error) {
	declared, declare := false, m.opts.Kind.declare
	opts := luavm.Options{
		Module: modules(m.opts.Dir, f),
		Functions: map[string]luavm.Function{
			// What it says was read from the file, before the user was asked.
			strings.TrimPrefix(declare, "ticketer."): func(context.Context, []any) ([]any, error) {
				if declared || !f.declared {
					return nil, Raise(errors.New(declare + "{...} must be the first statement of the file, and the only one"))
				}
				declared = true
				return nil, nil
			},
		},
	}
	if !m.opts.Kind.listed {
		opts.Values = map[string]any{"config": settings}
	}
	p := newPlugin(setup{kind: m.opts.Kind, name: f.name, permissions: f.permissions, limits: m.opts.Limits, lua: opts, apis: m.opts.APIs, failed: m.failed(f.file)})
	if _, err := p.do(m.ctx, false, func(ctx context.Context) ([]any, error) {
		return nil, p.state.Run(ctx, f.file, f.src)
	}); err != nil {
		p.cancel()
		p.stop()
		return nil, err
	}
	p.loading = false
	return p, nil
}

// replace puts a new version of a plugin in the place of the running one. The
// old one has ended when the new one starts, so that no two versions are at
// work.
func (m *Manager) replace(f found, p *Plugin) {
	if old := m.snapshot()[f.file].version; old != nil {
		old.stop()
	}
	m.mu.Lock()
	m.entries[f.file] = &entry{name: f.name, version: p}
	m.mu.Unlock()
	if err := p.start(m.ctx); err != nil {
		m.remove(f.file, true)
		m.loadFailed(f, err)
		return
	}
	slog.Info(m.opts.Kind.noun+" loaded", m.opts.Kind.noun, f.name, "file", f.file)
}

// remove stops a plugin, if it is running, and forgets its last error. If now
// is set, the call in progress is ended too.
func (m *Manager) remove(file string, now bool) {
	m.mu.Lock()
	e := m.entries[file]
	delete(m.entries, file)
	m.mu.Unlock()
	if e == nil || e.version == nil {
		return
	}
	if now {
		e.version.cancel()
	}
	e.version.stop()
	slog.Info(m.opts.Kind.noun+" stopped", m.opts.Kind.noun, e.name)
}

// failed returns what a plugin calls when a call to it failed. While the
// plugin is loading, whoever loads it has the error.
func (m *Manager) failed(file string) func(*Plugin, string, bool) {
	return func(p *Plugin, message string, fatal bool) {
		if fatal {
			message = "stopped until it is reloaded: " + message
		}
		m.mu.Lock()
		e := m.entries[file]
		current := e != nil && e.version == p
		if current {
			e.fail(message)
		}
		m.mu.Unlock()
		if !current {
			return
		}
		m.logFailure(m.opts.Kind.one()+" failed", p.name, message)
		if !fatal {
			return
		}
		m.inBackground(func() {
			done, err := m.change(m.ctx)
			if err != nil {
				return
			}
			defer done()
			m.mu.Lock()
			current := m.entries[file] == e && e.version == p
			if current {
				e.version = nil
			}
			m.mu.Unlock()
			if current {
				p.stop()
			}
		})
	}
}

// loadConfig runs config.lua, which returns a table of settings for each
// plugin. It has the sandbox and the limits of a plugin, and no permissions.
func (m *Manager) loadConfig() (map[string]map[string]any, error) {
	if m.opts.Kind.listed {
		return nil, nil
	}
	src, err := readScript(os.Stat, open, filepath.Join(m.opts.Dir, configFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", configFile, err)
	}
	p := newPlugin(setup{name: configFile, limits: m.opts.Limits})
	defer p.stop()
	defer p.cancel()
	results, err := p.do(m.ctx, false, func(ctx context.Context) ([]any, error) { return p.state.Eval(ctx, configFile, src) })
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	if len(results) == 0 || results[0] == nil {
		return out, nil
	}
	wrong := errors.New(configFile + ` must return a table with a table for each plugin, as in return { notify = { channel = "x" } }`)
	all, ok := results[0].(map[string]any)
	if !ok {
		return nil, wrong
	}
	for name, settings := range all {
		if out[name], ok = settings.(map[string]any); !ok {
			return nil, wrong
		}
	}
	return out, nil
}
