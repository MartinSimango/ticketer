//go:build unit

package scripting

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fixture is a manager with a directory of plugins. Its API has:
//
//	ticketer.note(value)     keeps the value in notes
//	ticketer.handle(fn)      keeps fn as the handler of the plugin, while it runs
//	ticketer.read()          needs tickets:read
//	ticketer.connect(h, p)   needs network:h:p
//	ticketer.hang()          ignores its context
//	ticketer.crash()         panics
//	ticketer.call_self(fn)   calls fn, which can't work
type fixture struct {
	*Manager
	t       *testing.T
	dir     string
	grants  string
	release chan struct{} // ends hang

	mu       sync.Mutex
	notes    []any
	handlers map[string]*Callback
	started  []string
	startErr error
}

func newFixture(t *testing.T, change ...func(*Options)) *fixture {
	base := t.TempDir()
	f := &fixture{
		t: t, dir: filepath.Join(base, "config"), grants: filepath.Join(base, "data", "config", "plugins.json"),
		release: make(chan struct{}), handlers: map[string]*Callback{},
	}
	opts := Options{Dir: f.dir, GrantsPath: f.grants, APIs: []API{f.api}, Limits: Limits{Timeout: 30 * time.Second, Grace: 200 * time.Millisecond}}
	for _, c := range change {
		c(&opts)
	}
	f.Manager = NewManager(opts)
	return f
}

func quick(o *Options) { o.Limits.Timeout = 300 * time.Millisecond }

// start starts the manager, and waits until it has loaded what there is.
func (f *fixture) start() *fixture {
	f.t.Helper()
	before := runtime.NumGoroutine()
	f.Start(f.t.Context())
	f.t.Cleanup(func() {
		close(f.release)
		f.Stop()
		for end := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		assert.LessOrEqual(f.t, runtime.NumGoroutine(), before, "goroutines are left")
	})
	f.background.Wait()
	return f
}

func (f *fixture) api(p *Plugin) []Function {
	return []Function{
		{Name: "note", Call: func(_ context.Context, args []any) ([]any, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.notes = append(f.notes, args...)
			return nil, nil
		}},
		{Name: "handle", Call: func(_ context.Context, args []any) ([]any, error) {
			cb := args[0].(*Callback)
			return nil, p.WhileRunning(func(context.Context) error {
				f.mu.Lock()
				defer f.mu.Unlock()
				if f.startErr != nil {
					return f.startErr
				}
				f.handlers[p.Name()] = cb
				f.started = append(f.started, "start")
				return nil
			}, func() {
				f.mu.Lock()
				defer f.mu.Unlock()
				delete(f.handlers, p.Name())
				f.started = append(f.started, "stop")
			})
		}},
		{Name: "read", Permission: TicketsRead, Call: func(context.Context, []any) ([]any, error) {
			return []any{map[string]any{"key": "TKT-1"}}, nil
		}},
		{Name: "connect", Call: func(_ context.Context, args []any) ([]any, error) {
			if err := p.RequireNetwork(args[0].(string), int(args[1].(float64))); err != nil {
				return nil, err
			}
			return nil, errors.New("connection refused")
		}},
		{Name: "hang", Call: func(context.Context, []any) ([]any, error) {
			<-f.release
			return nil, nil
		}},
		{Name: "crash", Call: func(context.Context, []any) ([]any, error) { panic("oh no") }},
		{Name: "call_self", Call: func(ctx context.Context, args []any) ([]any, error) {
			return args[0].(*Callback).Call(ctx)
		}},
	}
}

func (f *fixture) write(file, src string) {
	f.t.Helper()
	name := filepath.Join(f.dir, file)
	require.NoError(f.t, os.MkdirAll(filepath.Dir(name), 0o700))
	require.NoError(f.t, os.WriteFile(name, []byte(src), 0o600))
}

// enable writes a plugin and enables it with what it asks for.
func (f *fixture) enable(name, src string) Status {
	f.t.Helper()
	f.write("plugins/"+name+".lua", src)
	s, err := f.Enable(f.t.Context(), name, f.status(name).Permissions)
	require.NoError(f.t, err)
	return s
}

func (f *fixture) status(name string) Status {
	f.t.Helper()
	list, err := f.List()
	require.NoError(f.t, err)
	for _, s := range list {
		if s.Name == name {
			return s
		}
	}
	require.Fail(f.t, "no plugin", name)
	return Status{}
}

func (f *fixture) reload() {
	f.t.Helper()
	require.NoError(f.t, f.Reload(f.t.Context()))
}

func (f *fixture) handler(name string) *Callback {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.handlers[name]
}

// call calls what a plugin gave to ticketer.handle.
func (f *fixture) call(name string, args ...any) (any, error) {
	f.t.Helper()
	cb := f.handler(name)
	require.NotNil(f.t, cb, "%s has no handler", name)
	res, err := cb.Call(f.t.Context(), args...)
	if len(res) == 0 {
		return nil, err
	}
	return res[0], err
}

func (f *fixture) taken() []any {
	f.mu.Lock()
	defer f.mu.Unlock()
	notes := f.notes
	f.notes = nil
	return notes
}

const echo = `ticketer.handle(function(x) return x end)`

func TestManager_NothingThere(t *testing.T) {
	f := newFixture(t).start()
	list, err := f.List()
	require.NoError(t, err)
	assert.Empty(t, list)
	f.reload()
	assert.ErrorIs(t, f.Disable(t.Context(), "x"), ErrNotFound)
	_, err = f.Enable(t.Context(), "x", nil)
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = f.ReloadPlugin(t.Context(), "x")
	assert.ErrorIs(t, err, ErrNotFound)
	assert.NoDirExists(t, f.dir)
	assert.NoDirExists(t, filepath.Dir(f.grants))
}

func TestManager_RunsOnlyWhatIsEnabled(t *testing.T) {
	f := newFixture(t)
	f.write("plugins/a.lua", `ticketer.note("a")`)
	f.start()
	assert.Equal(t, Status{Name: "a", File: "plugins/a.lua", State: StateDisabled}, f.status("a"))
	f.reload()
	assert.Empty(t, f.taken(), "code of a plugin ran without the user's consent")

	s, err := f.Enable(t.Context(), "a", nil)
	require.NoError(t, err)
	assert.Equal(t, StateRunning, s.State)
	assert.Equal(t, []any{"a"}, f.taken())
	info, err := os.Stat(f.grants)
	require.NoError(t, err)
	if runtime.GOOS != "windows" { // which has no such modes
		assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
	}

	// The daemon is started again.
	again := NewManager(f.opts)
	again.Start(t.Context())
	again.background.Wait()
	assert.Equal(t, []any{"a"}, f.taken())
	again.Stop()

	require.NoError(t, f.Disable(t.Context(), "a"))
	assert.Equal(t, StateDisabled, f.status("a").State)
	f.reload()
	assert.Empty(t, f.taken())
	require.NoError(t, f.Disable(t.Context(), "a"), "twice is fine")
}

// Each of these is wrong in its own way, and must harm nobody else.
func TestManager_BadPluginsDontHarmOthers(t *testing.T) {
	bad := map[string]struct{ src, err string }{
		"loop":      {`while true do end`, "stopped after 300ms"},
		"caught":    {`while true do pcall(function() while true do end end) end`, "stopped after 300ms"},
		"recursion": {`local function f() return 1 + f() end f()`, "stack overflow"},
		"panic":     {`ticketer.crash()`, "internal error in ticketer.crash"},
		"syntax":    {`x = = 1`, "bad.lua:1"},
		"error":     {`error("my mistake")`, "my mistake"},
		"stuck":     {`ticketer.hang()`, errStuck.Error()},
		"self":      {`local r, err = ticketer.call_self(function() end); error(err)`, "can't wait for a call to itself"},
		"global":    {`nothing.here()`, "nil"},
	}
	for name, tt := range bad {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, quick).start()
			f.enable("good", echo)
			f.write("plugins/bad.lua", tt.src)
			s, err := f.Enable(t.Context(), "bad", nil)
			if err == nil {
				err = errors.New(s.Error)
				assert.Equal(t, StateFailed, s.State)
				assert.WithinDuration(t, time.Now(), s.ErrorAt, time.Minute)
			}
			assert.ErrorContains(t, err, tt.err)
			got, err := f.call("good", "hi")
			require.NoError(t, err)
			assert.Equal(t, "hi", got)

			f.enable("bad", echo)
			assert.Equal(t, StateRunning, f.status("bad").State, "it can be corrected")
			assert.Empty(t, f.status("bad").Error)
		})
	}
}

func TestManager_Permissions(t *testing.T) {
	f := newFixture(t).start()
	f.enable("none", `ticketer.handle(function() return ticketer.read() end)`)
	_, err := f.call("none")
	assert.ErrorContains(t, err, `the plugin "none" has no permission "tickets:read"`)
	assert.ErrorContains(t, err, "ticketer.plugin{...}")
	assert.Equal(t, StateRunning, f.status("none").State)

	reader := `ticketer.plugin{ name = "reader", permissions = { "tickets:read" } }
		ticketer.handle(function() return ticketer.read().key end)`
	f.write("plugins/r.lua", reader)
	for _, shown := range [][]string{nil, {TicketsWrite}, {TicketsRead, TicketsWrite}} {
		_, err = f.Enable(t.Context(), "reader", shown)
		var changed *PermissionsChangedError
		require.ErrorAs(t, err, &changed)
		assert.Equal(t, []string{TicketsRead}, changed.Permissions)
	}
	_, err = f.Enable(t.Context(), "reader", []string{"root"})
	assert.ErrorContains(t, err, `no permission "root"`)
	assert.Equal(t, StateDisabled, f.status("reader").State)
	_, err = f.Enable(t.Context(), "reader", []string{TicketsRead})
	require.NoError(t, err)
	got, err := f.call("reader")
	require.NoError(t, err)
	assert.Equal(t, "TKT-1", got)

	// New code with the same permissions needs no new grant.
	f.write("plugins/r.lua", reader+"\nticketer.note('new')")
	f.reload()
	assert.Equal(t, []any{"new"}, f.taken())

	// Asking for more does, and until then no version runs.
	f.write("plugins/r.lua", strings.Replace(reader, `"tickets:read"`, `"tickets:read", "tickets:write"`, 1)+"\nticketer.note('more')")
	assert.Equal(t, StateRunning, f.status("reader").State, "nothing changes before the reload")
	f.reload()
	s := f.status("reader")
	assert.Equal(t, StateNeedsPermission, s.State)
	assert.Equal(t, []string{TicketsRead, TicketsWrite}, s.Permissions)
	assert.Equal(t, []string{TicketsRead}, s.Granted)
	assert.Nil(t, f.handler("reader"))
	assert.Empty(t, f.taken())

	// Asking for less doesn't, and then it has less.
	f.write("plugins/r.lua", strings.Replace(reader, `"tickets:read"`, "", 1))
	f.reload()
	_, err = f.call("reader")
	assert.ErrorContains(t, err, "has no permission")
}

func TestManager_NetworkPermission(t *testing.T) {
	f := newFixture(t).start()
	f.enable("net", `ticketer.plugin{ permissions = { "network:API.example.com", "network:localhost:8080" } }
		ticketer.handle(function(h, p) local _, err = ticketer.connect(h, p); return err end)`)
	for host, want := range map[string]string{
		"api.example.com:443": "", "api.example.com:80": "", "API.EXAMPLE.COM:443": "", "localhost:8080": "",
		"api.example.com:8443": "network:api.example.com:8443", "example.com:443": "network:example.com",
		"x.api.example.com:443": "network:x.api.example.com", "localhost:80": "network:localhost",
		"api.example.com.evil.org:443": "network:api.example.com.evil.org",
	} {
		h, p, _ := strings.Cut(host, ":")
		var port float64
		_, _ = fmt.Sscan(p, &port)
		got, err := f.call("net", h, port)
		if want == "" {
			assert.NoError(t, err, host)
			assert.Equal(t, "connection refused", got, "an ordinary failure is returned")
		} else {
			assert.ErrorContains(t, err, `has no permission "`+want+`"`, host)
		}
		f.reload() // so that these don't count as failures in a row
	}
}

func TestNormalizePermissions(t *testing.T) {
	got, err := Plugins.NormalizePermissions([]string{"tickets:write", "network:Example.com:0443", "tickets:read", "tickets:write", "network:[0:0::1]:80", "network:127.0.0.1", "network:my_host"})
	require.NoError(t, err)
	assert.Equal(t, []string{"network:127.0.0.1", "network:[::1]:80", "network:example.com:443", "network:my_host", "tickets:read", "tickets:write"}, got)
	for _, p := range []string{
		"", "tickets", "tickets:*", "Tickets:read", " tickets:read", "network", "network:", "network:*", "network:*.example.com",
		"network:https://example.com", "network:example.com/x", "network:example.com:", "network:example.com:0", "network:example.com:70000",
		"network:a:b:80", "network:::1", "network:[::1", "network:[1.2.3.4]", "network:[fe80::1%en0]", "network:user@example.com", "network:a..b",
		"network:exa mple.com", "network:example.com\n", "network:ex\u0430mple.com", "network:-a.com", "network:example.com.", "network:" + strings.Repeat("a", 64),
	} {
		_, err := Plugins.NormalizePermissions([]string{p})
		assert.Error(t, err, "%q", p)
	}
	assert.True(t, allowsNetwork([]string{"network:[::1]:80"}, "::1", 80))
	assert.False(t, allowsNetwork([]string{"network:example.com"}, "example.com:443", 443))
	assert.False(t, allowsNetwork(nil, "", 443))
}

func TestManager_Declaration(t *testing.T) {
	f := newFixture(t).start()
	for src, want := range map[string]string{
		`ticketer.plugin{ name = 5 }`:                                         `"name" must be a text`,
		`ticketer.plugin{ name = {} }`:                                        "name must be a text",
		`ticketer.plugin{ name = "../x" }`:                                    "a plugin's name has",
		`ticketer.plugin{ name = "" }`:                                        "a plugin's name has",
		`ticketer.plugin{ permissions = "tickets:read" }`:                     "must be a list",
		`ticketer.plugin{ permissions = { 1 } }`:                              "a list of texts",
		`ticketer.plugin{ permissions = { x = "a" } }`:                        "a list of texts",
		`ticketer.plugin{ permissions = { "all" } }`:                          `no permission "all"`,
		`ticketer.plugin{ permission = { "tickets:read" } }`:                  `no field "permission"`,
		`ticketer.plugin{ description = {} }`:                                 "description must be a text",
		`ticketer.plugin{ description = "` + strings.Repeat("é", 201) + `" }`: "up to 200 characters",
		`ticketer.plugin{ name = "a" .. "b" }`:                                "p.lua:1",
		`ticketer.plugin{ permissions = { ticketer.config } }`:                "p.lua:1",
	} {
		f.write("plugins/p.lua", src)
		list, err := f.List()
		require.NoError(t, err)
		require.Len(t, list, 1, src)
		assert.Equal(t, StateFailed, list[0].State, src)
		assert.Contains(t, list[0].Error, want, src)
	}
	f.write("plugins/p.lua", `ticketer.plugin{ description = " Says\n  hello " }`)
	assert.Equal(t, "Says hello", f.status("p").Description, "in one line, and before anything of it runs")
	for _, src := range []string{
		`local x = 1; ticketer.plugin{ permissions = { "tickets:read" } }`,
		`ticketer.plugin{}; ticketer.plugin{ permissions = { "tickets:read" } }`,
		`ticketer.handle(function() end); local p = ticketer.plugin; p{}`,
	} {
		s := f.enable("p", src)
		assert.Equal(t, StateFailed, s.State, src)
		assert.Contains(t, s.Error, "must be the first statement", src)
	}
	f.write("plugins/huge.lua", strings.Repeat("-", 300<<10))
	assert.Contains(t, f.status("huge").Error, "256 KiB")
}

func TestManager_Names(t *testing.T) {
	f := newFixture(t).start()
	f.enable("b", `ticketer.note("b")`)
	assert.Equal(t, []any{"b"}, f.taken())
	// Another file takes the name, and comes first.
	f.write("plugins/a.lua", `ticketer.plugin{ name = "b" }; ticketer.note("a")`)
	f.reload()
	assert.Equal(t, []any{"b"}, f.taken())
	list, err := f.List()
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Contains(t, list[0].Error, `the name "b" is already used by plugins/b.lua`)
	assert.Equal(t, StateRunning, list[1].State)

	// The file that was enabled is gone: the other has no grant.
	require.NoError(t, os.Remove(filepath.Join(f.dir, "plugins/b.lua")))
	f.reload()
	assert.Empty(t, f.taken())
	assert.Equal(t, StateNeedsPermission, f.status("b").State)
	_, err = f.Enable(t.Context(), "b", nil)
	require.NoError(t, err)
	assert.Equal(t, []any{"a"}, f.taken())

	// It is running as b, and its file has another name now.
	f.write("plugins/a.lua", `ticketer.plugin{ name = "c" }; ticketer.note("a")`)
	require.NoError(t, f.Disable(t.Context(), "c"))
	assert.Equal(t, StateDisabled, f.status("c").State)
	f.write("plugins/a.lua", `ticketer.plugin{ name = "b" }; ticketer.note("a")`)
	f.reload()
	assert.Empty(t, f.taken())
}

func TestManager_Files(t *testing.T) {
	f := newFixture(t).start()
	f.write("plugins/one.lua", "")
	f.write("plugins/two/init.lua", "")
	f.write("plugins/three/other.lua", "")
	f.write("plugins/._one.lua", "junk")
	f.write("plugins/.git/init.lua", "junk")
	f.write("plugins/readme.md", "junk")
	f.write("elsewhere.lua", "")
	require.NoError(t, os.Symlink(filepath.Join(f.dir, "elsewhere.lua"), filepath.Join(f.dir, "plugins/link.lua")))
	require.NoError(t, os.Symlink("/nowhere", filepath.Join(f.dir, "plugins/broken.lua")))
	pipe := makePipe(t, filepath.Join(f.dir, "plugins/pipe.lua"))
	require.NoError(t, os.Mkdir(filepath.Join(f.dir, "plugins/dir.lua"), 0o700))
	list, err := f.List()
	require.NoError(t, err)
	names := map[string]string{}
	for _, s := range list {
		names[s.Name] = s.File + " " + s.Error
	}
	want := map[string]string{"one": "plugins/one.lua ", "two": "plugins/two/init.lua ", "link": "plugins/link.lua "}
	if pipe {
		want["pipe"] = "plugins/pipe.lua plugins/pipe.lua: it is not a file"
	}
	assert.Equal(t, want, names)
}

func TestManager_Require(t *testing.T) {
	f := newFixture(t).start()
	secret := filepath.Join(filepath.Dir(f.dir), "secret.lua")
	require.NoError(t, os.WriteFile(secret, []byte(`return "secret"`), 0o600))
	f.write("plugins/other.lua", `return "other"`)
	f.write("plugins/p/util.lua", `return { double = function(x) return 2 * x end }`)
	f.write("plugins/p/lib/deep.lua", `return require("util").double(4)`)
	f.write("plugins/p/bad.lua", `x = =`)
	require.NoError(t, os.Symlink(secret, filepath.Join(f.dir, "plugins/p/link.lua")))
	require.NoError(t, os.Symlink(filepath.Dir(f.dir), filepath.Join(f.dir, "plugins/p/up")))
	makePipe(t, filepath.Join(f.dir, "plugins/p/pipe.lua"))
	f.write("plugins/p/init.lua", `
		ticketer.note(require("util").double(2), require("lib.deep"), require("util") == require("util"))
		ticketer.handle(function(name) return require(name) end)`)
	_, err := f.Enable(t.Context(), "p", nil)
	require.NoError(t, err)
	assert.Equal(t, []any{4.0, 8.0, true}, f.taken())
	for _, name := range []string{
		"missing", "bad", "link", "up.secret", "pipe", "../other", "...other", "..other", ".other", "/etc/passwd", secret, "lib/deep", "util.lua", "", "a\x00b", "lib",
		strings.Repeat("a.", 5000) + "a",
	} {
		got, err := f.call("p", name)
		assert.Error(t, err, "%.50q gave %v", name, got)
		if err != nil && name != secret {
			assert.NotContains(t, err.Error(), filepath.Dir(f.dir), "a message has a path of this computer")
		}
		_, err = f.ReloadPlugin(t.Context(), "p")
		require.NoError(t, err)
	}
	s := f.enable("single", `require("util")`)
	assert.Contains(t, s.Error, "only a plugin with a directory of its own")
}

func TestManager_Config(t *testing.T) {
	f := newFixture(t).start()
	src := `ticketer.note(ticketer.config)`
	f.enable("a", src)
	assert.Equal(t, []any{map[string]any{}}, f.taken())

	f.write("config.lua", `local n = 1; return { a = { n = n, list = { "x" } }, b = { token = "b's" } }`)
	f.reload()
	assert.Equal(t, []any{map[string]any{"n": 1.0, "list": []any{"x"}}}, f.taken(), "each sees its own settings only")
	f.write("config.lua", ``)
	f.reload()
	assert.Equal(t, []any{map[string]any{}}, f.taken())

	f.enable("a", src+"\n"+echo)
	f.taken()
	for src, want := range map[string]string{
		`return 5`:                  "must return a table",
		`return { a = 5 }`:          "must return a table",
		`return { {} }`:             "must return a table",
		`x = =`:                     "config.lua:1",
		`error("no")`:               "no",
		`return ticketer.note("x")`: "config.lua:1",
		`ticketer.plugin{}`:         "config.lua:1",
		`require("a")`:              "config.lua:1",
	} {
		f.write("config.lua", src)
		f.reload()
		s := f.status("a")
		assert.Equal(t, StateRunning, s.State, "the old version goes on: %s", src)
		assert.Contains(t, s.Error, want, src)
	}
	assert.Empty(t, f.taken())
	require.NoError(t, os.Remove(filepath.Join(f.dir, "config.lua")))
	f.reload()
	assert.Empty(t, f.status("a").Error)
}

func TestManager_ConfigLoop(t *testing.T) {
	f := newFixture(t, quick)
	f.write("config.lua", `while true do end`)
	f.start()
	s := f.enable("a", "")
	assert.Equal(t, StateFailed, s.State)
	assert.Contains(t, s.Error, "stopped after 300ms")
}

func TestManager_Reload(t *testing.T) {
	f := newFixture(t).start()
	version := func(v string) string { return `ticketer.handle(function() return "` + v + `" end)` }
	f.enable("a", version("1"))
	f.enable("b", version("1"))
	first := f.handler("a")

	f.write("plugins/a.lua", version("2"))
	f.write("plugins/b.lua", version("2"))
	s, err := f.ReloadPlugin(t.Context(), "a")
	require.NoError(t, err)
	assert.Equal(t, StateRunning, s.State)
	got, err := f.call("a")
	require.NoError(t, err)
	assert.Equal(t, "2", got)
	got, err = f.call("b")
	require.NoError(t, err)
	assert.Equal(t, "1", got, "only a was reloaded")
	_, err = first.Call(t.Context())
	assert.ErrorIs(t, err, ErrStopped)

	// A version that doesn't load changes nothing, however far it gets.
	for _, src := range []string{"x = =", version("3") + `; error("late")`, `ticketer.plugin{ permissions = { "all" } }`} {
		f.write("plugins/a.lua", src)
		f.reload()
		s = f.status("a")
		assert.Equal(t, StateRunning, s.State)
		assert.NotEmpty(t, s.Error)
		got, err = f.call("a")
		require.NoError(t, err)
		assert.Equal(t, "2", got)
	}

	require.NoError(t, os.Remove(filepath.Join(f.dir, "plugins/a.lua")))
	assert.Equal(t, StateRunning, f.status("a").State, "still running, so still listed")
	f.reload()
	assert.Nil(t, f.handler("a"))
	list, err := f.List()
	require.NoError(t, err)
	require.Len(t, list, 1)

	require.NoError(t, os.Remove(filepath.Join(f.dir, "plugins/b.lua")))
	_, err = f.ReloadPlugin(t.Context(), "b")
	assert.ErrorIs(t, err, ErrNotFound)
	assert.Nil(t, f.handler("b"))
}

func TestManager_HooksRunOneVersionAtATime(t *testing.T) {
	f := newFixture(t).start()
	f.enable("a", echo+echo)
	f.reload()
	f.write("plugins/a.lua", echo+" error('no')")
	f.reload()
	require.NoError(t, f.Disable(t.Context(), "a"))
	assert.Equal(t, []string{"start", "start", "stop", "stop", "start", "start", "stop", "stop"}, f.started)

	f.startErr = errors.New("can't listen")
	s := f.enable("a", echo)
	assert.Equal(t, StateFailed, s.State)
	assert.Equal(t, "can't listen", s.Error)
	f.startErr = nil

	f.enable("a", `ticketer.handle(function() ticketer.handle(function() end) end)`)
	_, err := f.call("a")
	assert.ErrorContains(t, err, "only be used while the plugin is loaded")
}

func TestManager_DisabledAfterFailures(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.Limits.Failures = 3 }).start()
	f.enable("a", `ticketer.handle(function(ok) if not ok then error("bad day") end end)`)
	for _, ok := range []bool{false, false, true, false, false} {
		_, err := f.call("a", ok)
		assert.Equal(t, ok, err == nil)
	}
	s := f.status("a")
	assert.Equal(t, StateRunning, s.State, "a success starts the count again")
	assert.Contains(t, s.Error, "bad day")

	cb := f.handler("a")
	_, err := f.call("a", false)
	assert.ErrorContains(t, err, "bad day")
	_, err = cb.Call(t.Context(), true)
	assert.ErrorIs(t, err, ErrStopped)
	f.background.Wait()
	assert.Nil(t, f.handler("a"))
	s = f.status("a")
	assert.Equal(t, StateFailed, s.State)
	assert.Contains(t, s.Error, "stopped until it is reloaded")
	assert.Contains(t, s.Error, "bad day")

	f.reload()
	assert.Equal(t, StateRunning, f.status("a").State)
	assert.Empty(t, f.status("a").Error)
}

func TestManager_CallThatCantBeInterrupted(t *testing.T) {
	f := newFixture(t, quick).start()
	f.enable("a", `ticketer.handle(function() ticketer.hang() end)`)
	f.enable("b", echo)
	start := time.Now()
	_, err := f.call("a")
	assert.ErrorIs(t, err, errStuck)
	assert.Less(t, time.Since(start), 10*time.Second)
	f.background.Wait()
	assert.Equal(t, StateFailed, f.status("a").State)
	_, err = f.call("b")
	assert.NoError(t, err)
	f.reload()
	assert.Equal(t, StateRunning, f.status("a").State)
}

func TestManager_Memory(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.Limits.Memory = 32 << 20 }).start()
	f.enable("a", `ticketer.handle(function() local t = {} for i = 1, 1e9 do t[i] = { i } end end)`)
	_, err := f.call("a")
	assert.ErrorContains(t, err, errMemory.Error())
	f.background.Wait()
	s := f.status("a")
	assert.Equal(t, StateFailed, s.State, "once is enough")
	assert.Contains(t, s.Error, "too much memory")
}

func TestCallback_CancelledAndBusy(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.Limits.Queue, o.Limits.Failures = 2, 1 }).start()
	f.enable("a", `ticketer.handle(function(loop) ticketer.note(loop); while loop do end end)`)
	cb := f.handler("a")
	ctx, cancel := context.WithCancel(t.Context())
	var calls sync.WaitGroup
	looping := make(chan error, 1)
	calls.Go(func() { _, err := cb.Call(ctx, true); looping <- err })
	require.Eventually(t, func() bool { return len(f.taken()) == 1 }, 10*time.Second, time.Millisecond)

	short, cancelShort := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancelShort()
	for range 2 {
		calls.Go(func() {
			_, err := cb.Call(short, "queued")
			assert.ErrorIs(t, err, context.DeadlineExceeded)
		})
	}
	require.Eventually(t, func() bool { return len(cb.plugin.calls) == 2 }, 10*time.Second, time.Millisecond)
	_, err := cb.Call(t.Context(), false)
	assert.ErrorIs(t, err, ErrBusy)
	<-short.Done()
	cancel()
	assert.ErrorIs(t, <-looping, context.Canceled)
	calls.Wait()
	require.Eventually(t, func() bool { return len(cb.plugin.calls) == 0 }, 10*time.Second, time.Millisecond, "they leave the queue")

	_, err = cb.Call(t.Context(), false)
	require.NoError(t, err)
	assert.Equal(t, []any{false}, f.taken(), "calls that nobody waits for don't run")
	assert.Equal(t, StateRunning, f.status("a").State)
	assert.Empty(t, f.status("a").Error, "being cancelled is not a failure")
}

func TestManager_DisableEndsTheCallInProgress(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.Limits.Timeout = time.Minute }).start()
	f.enable("a", `ticketer.handle(function() ticketer.note(1); while true do end end)`)
	cb := f.handler("a")
	ended := make(chan error, 1)
	go func() { _, err := cb.Call(t.Context()); ended <- err }()
	require.Eventually(t, func() bool { return len(f.taken()) == 1 }, 10*time.Second, time.Millisecond)
	start := time.Now()
	require.NoError(t, f.Disable(t.Context(), "a"))
	assert.ErrorIs(t, <-ended, ErrStopped)
	assert.Less(t, time.Since(start), 10*time.Second)
}

func TestManager_Stop(t *testing.T) {
	for name, src := range map[string]string{
		"loading": `ticketer.note(1); while true do end`,
		"calling": `ticketer.handle(function() ticketer.note(1); while true do pcall(function() while true do end end) end end)`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, func(o *Options) { o.Limits.Timeout = time.Minute })
			f.write("plugins/a.lua", src)
			require.NoError(t, Plugins.writeGrants(f.grants, map[string]grant{"a": {Enabled: true, File: "plugins/a.lua"}}))
			ctx, cancel := context.WithCancel(t.Context())
			f.Start(ctx)
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				if name == "calling" {
					f.background.Wait()
					_, err := f.call("a")
					assert.ErrorIs(t, err, ErrStopped)
				}
			}()
			require.Eventually(t, func() bool { return len(f.taken()) == 1 }, 10*time.Second, time.Millisecond)
			start := time.Now()
			cancel()
			f.Stop()
			f.Stop()
			<-ended
			assert.Less(t, time.Since(start), 10*time.Second)
			assert.Error(t, f.Reload(t.Context()))
			_, err := f.Enable(t.Context(), "a", nil)
			assert.ErrorContains(t, err, "stopping")
		})
	}
}

func TestManager_StopLeavesAStuckCallBehind(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.Limits.Timeout = time.Minute })
	defer close(f.release)
	f.Start(t.Context())
	f.background.Wait() // or it might load the plugin a second time
	f.enable("a", `ticketer.handle(function() ticketer.note(1); ticketer.hang() end)`)
	go func() { _, _ = f.call("a") }()
	require.Eventually(t, func() bool { return len(f.taken()) == 1 }, 10*time.Second, time.Millisecond)
	start := time.Now()
	f.Stop()
	assert.Less(t, time.Since(start), 10*time.Second)
}

func TestManager_GrantsFile(t *testing.T) {
	f := newFixture(t).start()
	f.enable("a", echo)
	b, err := os.ReadFile(f.grants)
	require.NoError(t, err)
	assert.Regexp(t, `(?s)"plugins": \{\s+"a": \{\s+"enabled": true,\s+"file": "plugins/a.lua",\s+"permissions": \[\],\s+"granted_at": "20`, string(b))

	// It can't be read: nothing new runs, nothing is overwritten, and what runs
	// can still be stopped.
	require.NoError(t, os.WriteFile(f.grants, []byte(`{"plugins": `), 0o600))
	_, err = f.Enable(t.Context(), "a", nil)
	assert.ErrorContains(t, err, "not valid")
	assert.ErrorContains(t, f.Reload(t.Context()), "not valid")
	_, err = f.List()
	assert.ErrorContains(t, err, "not valid")
	assert.NotNil(t, f.handler("a"))
	assert.ErrorContains(t, f.Disable(t.Context(), "a"), "not valid")
	assert.Nil(t, f.handler("a"))
	b, err = os.ReadFile(f.grants)
	require.NoError(t, err)
	assert.Equal(t, `{"plugins": `, string(b))

	require.NoError(t, os.WriteFile(f.grants, []byte(`{}`), 0o600))
	_, err = f.Enable(t.Context(), "a", nil)
	require.NoError(t, err)
}

func TestManager_AtTheSameTime(t *testing.T) {
	f := newFixture(t).start()
	f.enable("a", echo)
	f.enable("b", echo)
	var work sync.WaitGroup
	for i := range 40 {
		work.Go(func() {
			switch i % 5 {
			case 0:
				assert.NoError(t, f.Reload(t.Context()))
			case 1:
				_, err := f.List()
				assert.NoError(t, err)
			case 2:
				assert.NoError(t, f.Disable(t.Context(), "a"))
			case 3:
				_, err := f.Enable(t.Context(), "a", nil)
				assert.NoError(t, err)
			default:
				if cb := f.handler("a"); cb != nil {
					if _, err := cb.Call(t.Context(), 1); err != nil {
						assert.ErrorIs(t, err, ErrStopped)
					}
				}
			}
		})
	}
	work.Wait()
	_, err := f.Enable(t.Context(), "a", nil)
	require.NoError(t, err)
	got, err := f.call("a", "x")
	require.NoError(t, err)
	assert.Equal(t, "x", got)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f.changing <- struct{}{}
	assert.ErrorIs(t, f.Reload(ctx), context.Canceled, "waiting for a turn can be ended")
	<-f.changing
}

// It has virtual time, so that however slow the computer is, none passes.
func TestScriptLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		before := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
		defer slog.SetDefault(before)
		l := newScriptLog("plugin", "noisy")
		for i := range 200 {
			l.write(slog.LevelInfo, fmt.Sprintf("message %d %s", i, strings.Repeat("x", 100_000)))
		}
		l.flush()
		assert.Less(t, out.Len(), 60*3000)
		assert.Contains(t, out.String(), "level=INFO msg=\"plugin: message 0 x")
		assert.Contains(t, out.String(), "plugin=noisy")
		assert.Contains(t, out.String(), `some messages were dropped" plugin=noisy count=150`)
		out.Reset()
		l.write(slog.LevelError, "too early")
		time.Sleep(logEvery)
		l.write(slog.LevelError, "a\nb")
		assert.NotContains(t, out.String(), "too early")
		assert.Contains(t, out.String(), `level=ERROR msg="plugin: a\nb"`)
	})
}
