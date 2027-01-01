//go:build unit

// The tests run real plugins against a real database. They run in synctest
// bubbles, where hours of timers and retries take no time, and synctest.Wait
// says when everything is idle. Receivers of HTTP requests are started outside
// the bubble: time in it stands still while something waits for the network.
package luaapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/automation"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/scripting/builtin"
	"github.com/MartinSimango/ticketer/internal/scripting/luaapi"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	month   = 30 * 24 * time.Hour
	ownPort = 7331
)

// fixture is a daemon without its server. Its plugins also have:
//
//	ticketer.note(value, ...)   keeps the values for taken
//	ticketer.sleep(seconds)     waits
type fixture struct {
	*testing.T
	store      *storage.Store
	dispatcher *events.Dispatcher
	manager    *scripting.Manager
	projects   *service.ProjectService
	columns    *service.ColumnService
	tickets    *service.TicketService
	history    *service.EventService
	actions    *scripting.Actions
	files      *scripting.Manager // the automations
	automation *service.AutomationService
	dir        string // the config directory
	agents     *agentRequests

	mu    sync.Mutex
	notes []any
}

// setup starts one with the project WEB and its ticket WEB-001, which are the
// events 1 and 2. Call stop at the end.
func setup(t *testing.T, opts safehttp.Options) *fixture {
	t.Helper()
	base := t.TempDir()
	store, err := storage.Open(t.Context(), filepath.Join(base, "ticketer.db"))
	require.NoError(t, err)
	store.OneConnection()
	f := &fixture{
		T: t, store: store, dir: filepath.Join(base, "lua"),
		projects: service.NewProjectService(store), columns: service.NewColumnService(store),
		tickets: service.NewTicketService(store), history: service.NewEventService(store),
	}
	_, err = f.projects.Create(t.Context(), api.ProjectCreate{Key: "WEB", Name: "Web App"})
	require.NoError(t, err)
	f.add("First")
	f.start(opts)
	return f
}

// start starts what runs in the background. In a bubble, wait for it before
// enabling a plugin: the first load would load it once more.
func (f *fixture) start(opts safehttp.Options) {
	f.Helper()
	opts.OwnPort = ownPort
	if opts.Timeout == 0 {
		opts.Timeout = luaapi.HTTPTimeout
	}
	f.dispatcher = events.NewDispatcher(f.store, month)
	runner := automation.NewRunner(f.store, f.dispatcher)
	require.NoError(f, f.dispatcher.Start(f.Context()))
	f.actions, f.agents = &scripting.Actions{}, &agentRequests{}
	lua := luaapi.New(luaapi.Services{
		Projects: f.projects, Columns: f.columns, Tickets: f.tickets, Events: f.dispatcher, Actions: f.actions, Agents: f.agents,
		HTTP: safehttp.New(opts), UserAgent: "Ticketer/test",
	})
	f.manager = scripting.NewManager(scripting.Options{
		Dir: f.dir, GrantsPath: filepath.Join(filepath.Dir(f.dir), "plugins.json"), BuiltIn: builtin.Plugins,
		APIs:   []scripting.API{lua, f.api},
		Limits: scripting.Limits{Timeout: time.Minute},
	})
	f.files = scripting.NewManager(scripting.Options{
		Kind: scripting.Automations, Dir: f.dir, GrantsPath: filepath.Join(filepath.Dir(f.dir), "automations.json"),
		APIs: []scripting.API{luaapi.NewForAutomations(luaapi.Services{
			Projects: f.projects, Columns: f.columns, Tickets: f.tickets, Actions: f.actions, Plugins: f.manager,
			HTTP: safehttp.New(opts), UserAgent: "Ticketer/test",
		}, runner), f.api},
		Limits: scripting.Limits{Timeout: time.Minute}, Forget: runner.Forget,
	})
	f.automation = service.NewAutomationService(f.store, f.files, runner, f.actions, f.manager)
	f.manager.Start(f.Context())
	f.files.Start(f.Context())
}

func (f *fixture) halt() {
	f.files.Stop()
	f.manager.Stop()
	f.dispatcher.Stop()
}

func (f *fixture) stop() {
	f.halt()
	_ = f.store.Close()
}

func (f *fixture) api(*scripting.Plugin) []scripting.Function {
	return []scripting.Function{
		{Name: "note", Call: func(_ context.Context, args []any) ([]any, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.notes = append(f.notes, args...)
			return nil, nil
		}},
		{Name: "sleep", Call: func(ctx context.Context, args []any) ([]any, error) {
			select {
			case <-time.After(time.Duration(args[0].(float64) * float64(time.Second))):
			case <-ctx.Done():
			}
			return nil, nil
		}},
	}
}

// taken returns what was noted since the last time.
func (f *fixture) taken() []any {
	f.mu.Lock()
	defer f.mu.Unlock()
	notes := f.notes
	f.notes = nil
	return notes
}

// bubble runs a test in virtual time.
func bubble(t *testing.T, test func(t *testing.T, f *fixture)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		f := setup(t, safehttp.Options{})
		defer f.stop()
		synctest.Wait()
		test(t, f)
	})
}

// add creates a ticket in WEB.
func (f *fixture) add(title string) *api.Ticket {
	f.Helper()
	ticket, err := f.tickets.Create(f.Context(), api.TicketCreate{Project: "WEB", Title: title})
	require.NoError(f, err)
	return ticket
}

func (f *fixture) move(id, status string) {
	f.Helper()
	_, err := f.tickets.Move(f.Context(), id, api.TicketMove{Status: status})
	require.NoError(f, err)
}

func (f *fixture) write(file, src string) {
	f.Helper()
	name := filepath.Join(f.dir, file)
	require.NoError(f, os.MkdirAll(filepath.Dir(name), 0o700))
	require.NoError(f, os.WriteFile(name, []byte(src), 0o600))
}

func (f *fixture) status(name string) scripting.Status {
	f.Helper()
	list, err := f.manager.List()
	require.NoError(f, err)
	for _, s := range list {
		if s.Name == name {
			return s
		}
	}
	require.Fail(f, "no plugin", name)
	return scripting.Status{}
}

// enable enables a plugin with what its file asks for.
func (f *fixture) enable(name string) scripting.Status {
	f.Helper()
	s, err := f.manager.Enable(f.Context(), name, f.status(name).Permissions)
	require.NoError(f, err)
	return s
}

// run writes and enables a plugin that has the permissions.
func (f *fixture) run(name string, permissions []string, src string) scripting.Status {
	f.Helper()
	f.write("plugins/"+name+".lua", declare(permissions)+src)
	return f.enable(name)
}

// running is run for a plugin that must load.
func (f *fixture) running(name string, permissions []string, src string) {
	f.Helper()
	s := f.run(name, permissions, src)
	require.Equal(f, scripting.StateRunning, s.State, s.Error)
	require.Empty(f, s.Error)
}

func declare(permissions []string) string {
	quoted := make([]string, len(permissions))
	for i, p := range permissions {
		quoted[i] = fmt.Sprintf("%q", p)
	}
	return "ticketer.plugin{ permissions = { " + strings.Join(quoted, ", ") + " } }\n"
}

// events returns the events after the one with this id.
func (f *fixture) events(after string) []api.Event {
	f.Helper()
	out, err := f.history.List(f.Context(), service.EventFilter{After: after})
	require.NoError(f, err)
	return out
}

// plain is v as a script gives it back: to Lua, an empty list is an empty table.
func plain(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	var out any
	require.NoError(t, json.Unmarshal(bytes.ReplaceAll(b, []byte("[]"), []byte("{}")), &out))
	return out
}

// logs returns what is logged from now on, until the test ends.
func logs(t *testing.T) *buffer {
	b := &buffer{}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })
	return b
}

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

var (
	all    = []string{"tickets:read", "tickets:write", "projects:read", "projects:write"}
	reader = []string{"tickets:read"}
	editor = []string{"tickets:read", "tickets:write"}
)

func without(permission string) []string {
	var out []string
	for _, p := range all {
		if p != permission {
			out = append(out, p)
		}
	}
	return out
}

// Each function does what the service does, and only with its permission.
func TestFunctions(t *testing.T) {
	for name, tt := range map[string]struct {
		permission, call string
		want             func(f *fixture) any
	}{
		"ticket.get": {"tickets:read", `ticketer.ticket.get("web-001")`, func(f *fixture) any {
			out, err := f.tickets.Get(f.Context(), "WEB-001")
			require.NoError(f, err)
			return out
		}},
		"ticket.list": {"tickets:read", `ticketer.ticket.list()`, func(f *fixture) any {
			out, err := f.tickets.List(f.Context(), service.TicketFilter{})
			require.NoError(f, err)
			require.Len(f, out, 1)
			return out
		}},
		"ticket.create": {"tickets:write", `ticketer.ticket.create{ project = "WEB", title = " New ", description = "D", type = "bug",
				status = "todo", priority = "high", effort = "low", assignee = "ada", labels = { "a", "b" } }`, func(f *fixture) any {
			out, err := f.tickets.Get(f.Context(), "WEB-002")
			require.NoError(f, err)
			assert.Equal(f, &api.Ticket{
				Id: "WEB-002", ProjectId: "PROJ-1", Title: "New", Description: "D", Type: api.Bug, Status: "todo", Priority: api.High, Effort: api.EffortLow,
				Assignee: "ada", Labels: []string{"a", "b"}, Position: out.Position, CreatedAt: out.CreatedAt, UpdatedAt: out.UpdatedAt,
			}, out)
			return out
		}},
		"ticket.update": {"tickets:write", `ticketer.ticket.update("WEB-001", { title = "Better", labels = {}, priority = "low" })`, func(f *fixture) any {
			out, err := f.tickets.Get(f.Context(), "WEB-001")
			require.NoError(f, err)
			assert.Equal(f, "Better", out.Title)
			assert.Equal(f, api.Low, out.Priority)
			return out
		}},
		"ticket.move": {"tickets:write", `ticketer.ticket.move("WEB-001", { status = "done", position = 0 })`, func(f *fixture) any {
			out, err := f.tickets.Get(f.Context(), "WEB-001")
			require.NoError(f, err)
			assert.Equal(f, "done", out.Status)
			return out
		}},
		"project.get": {"projects:read", `ticketer.project.get("web")`, func(f *fixture) any {
			out, err := f.projects.Get(f.Context(), "WEB")
			require.NoError(f, err)
			return out
		}},
		"project.list": {"projects:read", `ticketer.project.list()`, func(f *fixture) any {
			out, err := f.projects.List(f.Context())
			require.NoError(f, err)
			return out
		}},
		"column.list": {"projects:read", `ticketer.column.list("WEB")`, func(f *fixture) any {
			out, err := f.columns.List(f.Context(), "WEB")
			require.NoError(f, err)
			require.Len(f, out, 5)
			return out
		}},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(t *testing.T, f *fixture) {
				before := len(f.events(""))
				s := f.run("without", without(tt.permission), `ticketer.note((`+tt.call+`))`)
				assert.Equal(t, scripting.StateFailed, s.State)
				assert.Contains(t, s.Error, `has no permission "`+tt.permission+`"`)
				assert.Empty(t, f.taken())
				assert.Len(t, f.events(""), before, "nothing changed")

				f.running("with", all, `ticketer.note((`+tt.call+`))`)
				got := f.taken()
				require.Len(t, got, 1)
				assert.Equal(t, plain(t, tt.want(f)), got[0])
			})
		})
	}
}

func TestListFilter(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.add("Second")
		f.move("WEB-002", "todo")
		f.running("a", all, `
			local function ids(filter)
				local out = ""
				for _, ticket in ipairs(ticketer.ticket.list(filter)) do out = out .. ticket.id .. " " end
				ticketer.note(out)
			end
			ids{}
			ids{ project = "WEB", status = "todo" }
			ids{ q = "first" }
			ids{ label = "none" }`)
		assert.Equal(t, []any{"WEB-001 WEB-002 ", "WEB-002 ", "WEB-001 ", ""}, f.taken())
	})
}

func TestFailuresAndMistakes(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		// What goes wrong is returned.
		for call, want := range map[string]string{
			`ticketer.ticket.get("NO-1")`:                                             "Ticket not found: NO-1",
			`ticketer.ticket.list{ project = "NO" }`:                                  "Project not found: NO",
			`ticketer.ticket.create{ title = "x" }`:                                   "project is required",
			`ticketer.ticket.create{ project = "WEB", type = "x", priority = "y" }`:   `title is required; Invalid type: "x" (use one of: story, task, bug, epic); Invalid priority: "y" (use one of: low, medium, high, urgent)`,
			`ticketer.ticket.update("WEB-001", { status = "x" })`:                     `Invalid status: "x" (use one of: backlog, todo, in_progress, under_review, done)`,
			`ticketer.ticket.move("WEB-001", { status = "todo", position = -1 })`:     "position can't be negative",
			`ticketer.project.get("NO")`:                                              "Project not found: NO",
			`ticketer.column.list("NO")`:                                              "Project not found: NO",
			`ticketer.webhook.post("file:///etc/passwd", {})`:                         "the URL must start with http:// or https://",
			`ticketer.webhook.post("http://localhost:99999", {})`:                     "the URL's port is not valid",
			`ticketer.webhook.post("http://ada:secret@localhost", { text = "text" })`: "the URL must not contain a username or password",
		} {
			f.running("a", all, `ticketer.note(`+call+`)`)
			assert.Equal(t, []any{nil, want}, f.taken(), call)
		}
		// Mistakes in the script are thrown.
		for call, want := range map[string]string{
			`ticketer.ticket.get()`:                                                "argument 1 of ticketer.ticket.get must be a text: a ticket's id",
			`ticketer.ticket.get(5)`:                                               "must be a text",
			`ticketer.ticket.list("todo")`:                                         "must be a table with names",
			`ticketer.ticket.list{ "todo" }`:                                       "must be a table with names",
			`ticketer.ticket.list{ limit = 5 }`:                                    `argument 1 of ticketer.ticket.list can't have the field "limit"`,
			`ticketer.ticket.create("x")`:                                          "must be a table with names",
			`ticketer.ticket.create{ project = "WEB", title = 5 }`:                 `wrong type of value in the field "title"`,
			`ticketer.ticket.create{ project = "WEB", title = function() end }`:    "can't be used here",
			`ticketer.ticket.update("WEB-001")`:                                    "argument 2 of ticketer.ticket.update must be a table",
			`ticketer.ticket.update("WEB-001", { id = "WEB-002" })`:                `can't have the field "id"`,
			`ticketer.ticket.update("WEB-001", { labels = "a" })`:                  `the field "labels"`,
			`ticketer.ticket.update("WEB-001", { labels = { 1 } })`:                `the field "labels`,
			`ticketer.ticket.move("WEB-001", "done")`:                              "must be a table with names",
			`ticketer.ticket.move("WEB-001", { status = "todo", position = 1.5 })`: `the field "position"`,
			`ticketer.ticket.move("WEB-001", { status = "todo", position = 1/0 })`: "infinite or not a number",
			`ticketer.ticket.update("WEB-001", { title = ("x"):rep(6e6) })`:        "is larger than 5 MiB",
			`ticketer.project.get()`:                                               "must be a text",
			`ticketer.column.list({})`:                                             "must be a text",
			`ticketer.on("ticket.moved")`:                                          "argument 2 of ticketer.on must be a function",
			`ticketer.on("ticket.*", print)`:                                       `is "ticket.*", and there is no such event; there are [ticket.created `,
			`ticketer.on(nil, print)`:                                              "must be a text",
			`ticketer.timer.every(4.9, print)`:                                     "must be a number of seconds from 5 to 2592000",
			`ticketer.timer.every(1e300, print)`:                                   "must be a number of seconds",
			`ticketer.timer.every(0/0, print)`:                                     "must be a number of seconds",
			`ticketer.timer.every("5", print)`:                                     "must be a number of seconds",
			`ticketer.timer.every(5)`:                                              "argument 2 of ticketer.timer.every must be a function",
			`for i = 1, 17 do ticketer.timer.every(5, print) end`:                  "at most 16 timers",
		} {
			s := f.run("b", all, call)
			assert.Equal(t, scripting.StateFailed, s.State, call)
			assert.Contains(t, s.Error, want, call)
			require.NoError(t, f.manager.Disable(t.Context(), "b"))
		}
		first, err := f.tickets.Get(t.Context(), "WEB-001")
		require.NoError(t, err)
		assert.Equal(t, first.CreatedAt, first.UpdatedAt)
	})
}

// A plugin that may only write must not read by writing.
func TestWriteOnly(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", []string{"tickets:write"}, `
			ticketer.note((ticketer.ticket.update("WEB-001", {})))
			ticketer.note((ticketer.ticket.move("WEB-001", { status = "todo" })))
			ticketer.note((ticketer.ticket.create{ project = "WEB", title = "x" }))`)
		assert.Equal(t, []any{map[string]any{"id": "WEB-001"}, map[string]any{"id": "WEB-001"}, map[string]any{"id": "WEB-002"}}, f.taken())
	})
}

func TestInternalErrorsStayInside(t *testing.T) {
	out := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		require.NoError(t, f.store.Close())
		f.running("a", all, `ticketer.note(ticketer.ticket.get("SECRET-1"))`)
		assert.Equal(t, []any{nil, "internal error"}, f.taken())
	})
	assert.Contains(t, out.String(), "function=ticketer.ticket.get")
	assert.NotContains(t, out.String(), "SECRET")
}

func TestOriginAndDepth(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", editor, `
			ticketer.ticket.create{ project = "WEB", title = "loaded" }
			ticketer.on("ticket.moved", function(e)
				ticketer.note(e)
				ticketer.ticket.create{ project = "WEB", title = "reaction" }
			end)
			ticketer.timer.every(60, function() ticketer.ticket.create{ project = "WEB", title = "timer" } end)`)
		f.move("WEB-001", "todo")
		time.Sleep(61 * time.Second)
		synctest.Wait()
		var got []string
		for _, e := range f.events("2") {
			got = append(got, fmt.Sprintf("%s %s %d", e.EntityId, e.Origin, e.Depth))
		}
		assert.Equal(t, []string{"WEB-002 plugin:a 1", "WEB-001 api 0", "WEB-003 plugin:a 1", "WEB-004 plugin:a 1"}, got)

		notes := f.taken()
		require.Len(t, notes, 1)
		assert.Equal(t, plain(t, f.events("3")[0]), notes[0], "an event is what the HTTP API shows")
	})
}

// What a plugin can learn from an event is no more than it may read.
func TestEventPermissions(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		for _, typ := range events.Types {
			kind, _, _ := strings.Cut(string(typ), ".")
			permission := map[string]string{"ticket": "tickets:read", "project": "projects:read", "column": "projects:read", "agent": "tickets:read", "questions": "tickets:read", "spec": "tickets:read"}[kind]
			require.NotEmpty(t, permission, "decide what %s needs", typ)
			on := fmt.Sprintf(`ticketer.on(%q, function(e) ticketer.note(e.type) end)`, typ)
			s := f.run("without", without(permission), on)
			assert.Equal(t, scripting.StateFailed, s.State)
			assert.Contains(t, s.Error, `has no permission "`+permission+`"`, typ)
			f.running(strings.ReplaceAll(string(typ), ".", "-"), []string{permission}, on)
		}
		_, err := f.columns.Create(t.Context(), "WEB", api.ColumnCreate{Name: "Extra"})
		require.NoError(t, err)
		require.NoError(t, f.tickets.Delete(t.Context(), "WEB-001"))
		require.NoError(t, f.projects.Delete(t.Context(), "WEB"))
		synctest.Wait()
		assert.ElementsMatch(t, []any{"column.created", "ticket.deleted", "project.deleted"}, f.taken())
	})
}

func mover(from, to string) string {
	return fmt.Sprintf(`ticketer.on("ticket.moved", function(e)
		if e.data.to == %q then
			local _, err = ticketer.ticket.move(e.entity_id, { status = %q })
			ticketer.note(err or "moved")
		end
	end)`, from, to)
}

func TestLoops(t *testing.T) {
	out := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("ping", editor, mover("todo", "done"))
		f.running("pong", editor, mover("done", "todo"))
		f.running("watch", reader, `local n = 0
			ticketer.on("ticket.moved", function(e) n = n + 1; if e.depth == 5 then ticketer.note("all " .. n) end end)`)
		f.move("WEB-001", "todo")
		time.Sleep(time.Hour)
		synctest.Wait()

		var depths []int
		for _, e := range f.events("2") {
			depths = append(depths, e.Depth)
		}
		assert.Equal(t, []int{0, 1, 2, 3, 4, 5}, depths)
		notes := f.taken()
		assert.Len(t, notes, 7)
		assert.Contains(t, notes, "all 6", "who only watches gets every event")
		assert.Contains(t, notes, events.ErrTooDeep.Error())
		ticket, err := f.tickets.Get(t.Context(), "WEB-001")
		require.NoError(t, err)
		assert.Equal(t, "done", ticket.Status, "the refused move did nothing")
		assert.Contains(t, f.status("pong").Error, "number 6 in a chain of changes")
		assert.Equal(t, 1, strings.Count(out.String(), "level=ERROR"))
		assert.Regexp(t, `level=ERROR msg="a plugin failed" plugin=pong error=".*number 6 in a chain`, out.String())

		// They go on, and a new change starts a new chain.
		assert.Equal(t, scripting.StateRunning, f.status("ping").State)
		f.move("WEB-001", "todo")
		synctest.Wait()
		assert.Len(t, f.events("8"), 6)
	})
}

func TestLoopOfOnePlugin(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", editor, `ticketer.on("ticket.created", function()
			assert(ticketer.ticket.create{ project = "WEB", title = "x" })
		end)`)
		f.add("x")
		time.Sleep(4 * time.Hour) // the last one throws, and is tried again
		synctest.Wait()
		assert.Len(t, f.events("2"), 1+events.MaxDepth)
		assert.Equal(t, scripting.StateRunning, f.status("a").State)
	})
}

func TestFailingHandler(t *testing.T) {
	out := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("bad", reader, `
			local tries = 0
			ticketer.on("ticket.created", function(e) ticketer.note("before " .. e.entity_id) end)
			ticketer.on("ticket.created", function(e)
				tries = tries + 1
				if e.entity_id == "WEB-002" and tries < 8 then error("can't handle " .. e.data.ticket.title) end
				ticketer.note("bad " .. e.entity_id .. " " .. tries)
			end)
			ticketer.on("ticket.created", function(e) ticketer.note("after " .. e.entity_id) end)`)
		f.running("good", reader, `ticketer.on("ticket.created", function(e) ticketer.note("good " .. e.entity_id) end)`)
		f.add("the secret plan")
		synctest.Wait()
		assert.ElementsMatch(t, []any{"before WEB-002", "after WEB-002", "good WEB-002"}, f.taken())
		assert.Contains(t, f.status("bad").Error, "can't handle the secret plan", "the author has to know")

		// More failures than stop a plugin, but all about the same event.
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		assert.Equal(t, []any{"bad WEB-002 8"}, f.taken(), "only the handler that failed is called again")
		f.add("next")
		synctest.Wait()
		assert.ElementsMatch(t, []any{"before WEB-003", "bad WEB-003 9", "after WEB-003", "good WEB-003"}, f.taken())
		assert.Equal(t, scripting.StateRunning, f.status("bad").State)
	})
	for line := range strings.Lines(out.String()) {
		if strings.Contains(line, "consumer=plugin:bad") {
			assert.NotContains(t, line, "secret", "a consumer's error is stored")
		}
	}
	assert.Contains(t, out.String(), "consumer=plugin:bad")
}

func TestHandlerThatNeverSucceeds(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", reader, `ticketer.on("ticket.created", function(e) ticketer.note(e.entity_id); error("no") end)`)
		f.add("x")
		time.Sleep(4 * time.Hour)
		synctest.Wait()
		assert.Len(t, f.taken(), 10)
		assert.Equal(t, scripting.StateRunning, f.status("a").State)

		// Different events count, together with the first one.
		for range 7 {
			f.add("x")
		}
		synctest.Wait()
		assert.Equal(t, scripting.StateFailed, f.status("a").State)
		assert.Len(t, f.taken(), 4)

		// What it didn't handle waits for it.
		f.write("plugins/a.lua", declare(reader)+`ticketer.on("ticket.created", function(e) ticketer.note(e.entity_id) end)`)
		require.NoError(t, f.manager.Reload(t.Context()))
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.ElementsMatch(t, []any{"WEB-003", "WEB-004", "WEB-005", "WEB-006", "WEB-007", "WEB-008", "WEB-009"}, f.taken())
	})
}

func TestEventsWhileNotRunning(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		src := `ticketer.on("ticket.created", function(e) ticketer.note(e.entity_id) end)`
		f.running("a", reader, src)
		synctest.Wait()
		assert.Empty(t, f.taken(), "nothing from before")

		f.halt()
		f.add("while the daemon is down")
		f.start(safehttp.Options{})
		synctest.Wait()
		assert.Equal(t, []any{"WEB-002"}, f.taken())

		require.NoError(t, f.manager.Disable(t.Context(), "a"))
		f.add("while it is disabled")
		synctest.Wait()
		assert.Empty(t, f.taken())
		f.running("a", reader, src)
		synctest.Wait()
		assert.Equal(t, []any{"WEB-003"}, f.taken())
	})
}

func TestReloadDuringAHandler(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", reader, `ticketer.on("ticket.created", function(e)
			ticketer.note("begin " .. e.entity_id); ticketer.sleep(3); ticketer.note("end " .. e.entity_id)
		end)`)
		f.add("x")
		f.add("y")
		synctest.Wait()
		require.NoError(t, f.manager.Reload(t.Context()))
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, []any{"begin WEB-002", "end WEB-002", "begin WEB-003", "end WEB-003"}, f.taken(), "once each")

		// Disabling doesn't wait, so the event comes again.
		f.add("z")
		synctest.Wait()
		began := time.Now()
		require.NoError(t, f.manager.Disable(t.Context(), "a"))
		assert.Less(t, time.Since(began), time.Second)
		f.taken()
		f.enable("a")
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, []any{"begin WEB-004", "end WEB-004"}, f.taken())
	})
}

func TestOnlyWhileLoading(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", reader, `ticketer.on("ticket.created", function()
			ticketer.note(pcall(ticketer.on, "ticket.created", print))
			ticketer.note(pcall(ticketer.timer.every, 5, print))
		end)`)
		f.add("x")
		synctest.Wait()
		notes := f.taken()
		require.Len(t, notes, 4)
		assert.Contains(t, notes[1], "only be used while the plugin is loaded")
		assert.Contains(t, notes[3], "only be used while the plugin is loaded")

		// A version that doesn't load listens to nothing.
		f.run("b", reader, `ticketer.on("ticket.created", function() ticketer.note("b") end)
			ticketer.timer.every(5, function() ticketer.note("b") end)
			error("late")`)
		f.add("x")
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.NotContains(t, f.taken(), "b")
	})
}

func TestTimer(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", nil, `ticketer.timer.every(60, function() ticketer.note(os.time()) end)`)
		began := time.Now()
		time.Sleep(3*time.Minute + time.Second)
		at := func(d time.Duration) any { return float64(began.Add(d).Unix()) }
		assert.Equal(t, []any{at(time.Minute), at(2 * time.Minute), at(3 * time.Minute)}, f.taken())

		time.Sleep(50 * time.Second)
		require.NoError(t, f.manager.Reload(t.Context()))
		time.Sleep(59 * time.Second)
		assert.Empty(t, f.taken(), "the old one is gone, and the new one starts again")
		time.Sleep(time.Second)
		synctest.Wait()
		assert.Len(t, f.taken(), 1)
		require.NoError(t, f.manager.Disable(t.Context(), "a"))
		time.Sleep(time.Hour)
		assert.Empty(t, f.taken())
	})
}

func TestTimer_RunsDontOverlap(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", nil, `
			local n = 0
			ticketer.timer.every(10, function() n = n + 1; ticketer.note("begin " .. n); ticketer.sleep(25); ticketer.note("end " .. n) end)`)
		time.Sleep(61 * time.Second) // runs begin after 10, 35 and 60 seconds
		assert.Equal(t, []any{"begin 1", "end 1", "begin 2", "end 2", "begin 3"}, f.taken())

		require.NoError(t, f.manager.Reload(t.Context()))
		assert.Equal(t, []any{"end 3"}, f.taken(), "a reload lets a run finish")
		time.Sleep(11 * time.Second)
		began := time.Now()
		require.NoError(t, f.manager.Disable(t.Context(), "a"))
		assert.Less(t, time.Since(began), time.Second, "disabling doesn't")
	})
}

func TestTimer_Failures(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("bad", nil, `ticketer.timer.every(10, function() ticketer.note("bad"); error("no") end)`)
		f.running("good", nil, `ticketer.timer.every(60, function() ticketer.note("good") end)`)
		time.Sleep(121 * time.Second)
		assert.Equal(t, []any{"bad", "bad", "bad", "bad", "bad", "good", "good"}, f.taken())
		assert.Equal(t, scripting.StateFailed, f.status("bad").State)
		assert.Equal(t, scripting.StateRunning, f.status("good").State)
	})
}

// A stopped daemon ends whatever is going on.
func TestStop(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", reader, `
			ticketer.timer.every(5, function() ticketer.note(1); ticketer.sleep(50) end)
			ticketer.on("ticket.created", function() ticketer.note(3); ticketer.sleep(50) end)`)
		f.running("b", reader, `ticketer.on("ticket.created", function() ticketer.note(2); ticketer.sleep(50) end)`)
		time.Sleep(6 * time.Second)
		f.add("x")
		synctest.Wait()
		assert.ElementsMatch(t, []any{1.0, 2.0}, f.taken())
		began := time.Now()
		f.halt()
		assert.Less(t, time.Since(began), time.Second)
		f.start(safehttp.Options{}) // for the end of the test
	})
}

func TestDepthLimitIsForEveryChange(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		_, err := f.tickets.Create(events.WithOrigin(t.Context(), "plugin:x", events.MaxDepth), api.TicketCreate{Project: "WEB", Title: "x"})
		assert.NoError(t, err)
		_, err = f.tickets.Create(events.WithOrigin(t.Context(), "plugin:x", events.MaxDepth+1), api.TicketCreate{Project: "WEB", Title: "x"})
		assert.ErrorIs(t, err, events.ErrTooDeep)
		list, err := f.tickets.List(t.Context(), service.TicketFilter{})
		require.NoError(t, err)
		assert.Len(t, list, 2)
	})
}
