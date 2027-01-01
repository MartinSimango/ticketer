//go:build unit

package luaapi_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// Those tests that don't look at the log run at the same time, to save time.

// writeRules writes a file with rules that asks for the permissions.
func (f *fixture) writeRules(name string, permissions []string, src string) {
	f.Helper()
	quoted := make([]string, len(permissions))
	for i, p := range permissions {
		quoted[i] = strconv.Quote(p)
	}
	f.write("automations/"+name+".lua", "ticketer.permissions{ "+strings.Join(quoted, ", ")+" }\n"+src)
}

// enableRules enables a file with what it asks for.
func (f *fixture) enableRules(name string) *api.Automation {
	f.Helper()
	a, err := f.automation.Get(f.Context(), name)
	require.NoError(f, err)
	a, err = f.automation.Enable(f.Context(), name, api.PluginEnable{Permissions: a.Permissions})
	require.NoError(f, err)
	return a
}

// rules writes and enables a file with rules that must load.
func (f *fixture) rules(name string, permissions []string, src string) {
	f.Helper()
	f.writeRules(name, permissions, src)
	a := f.enableRules(name)
	require.Equal(f, api.PluginRunning, a.State, "%v", a.Error)
	require.Nil(f, a.Error)
}

func (f *fixture) reloadRules(name string, permissions []string, src string) *api.Automation {
	f.Helper()
	f.writeRules(name, permissions, src)
	a, err := f.automation.Reload(f.Context(), name)
	require.NoError(f, err)
	return a
}

func (f *fixture) ran(filter service.RunFilter) []api.AutomationRun {
	f.Helper()
	runs, err := f.automation.Runs(f.Context(), filter)
	require.NoError(f, err)
	return runs
}

// runs returns the history, oldest first, as "rule ticket status attempts".
func (f *fixture) runs() []string {
	f.Helper()
	out := []string{}
	for _, r := range f.ran(service.RunFilter{}) {
		out = append([]string{fmt.Sprintf("%s %s %s %d", r.Rule, r.EntityId, r.Status, r.Attempts)}, out...)
	}
	return out
}

// comeAgain has an event delivered once more, as if the daemon had ended before
// it could note that an automation was done with it.
func (f *fixture) comeAgain(automation, event string) {
	f.Helper()
	id, err := strconv.ParseInt(event, 10, 64)
	require.NoError(f, err)
	require.NoError(f, f.store.Tx(f.Context(), func(q *storage.Queries) error {
		return q.SetEventFailure(f.Context(), db.SetEventFailureParams{EventID: id, Consumer: "automation:" + automation, Attempts: 1, NextAttemptAt: new(storage.Now())})
	}))
}

// noter offers actions that note what they are called with. test.flaky fails
// until something is in ok.
const noter = `
	ok = false
	ticketer.action.register("test.note", function(ticket, config) ticketer.note(ticket.id .. (config.add or "")) return { id = ticket.id } end)
	ticketer.action.register("test.flaky", function(ticket)
		ticketer.note("try " .. ticket.id)
		if not ok then return nil, "secret of " .. ticket.title end
	end)
	ticketer.action.register("test.ok", function() ok = true end)
	ticketer.action.register("test.throw", function(ticket) error("thrown for " .. ticket.title) end)`

var notes = []string{"tickets:read", "action:test.note", "action:test.flaky", "action:test.throw"}

func rule(name, on, when, run, config string) string {
	return fmt.Sprintf("ticketer.automation{ name = %q, on = %q, when = %s, run = %q, config = %s }\n", name, on, when, run, config)
}

func note(name, on, when string) string { return rule(name, on, when, "test.note", "nil") }

func TestAutomation_Matches(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		_, err := f.projects.Create(t.Context(), api.ProjectCreate{Key: "APP", Name: "App"})
		require.NoError(t, err)
		f.running("p", reader, noter)
		f.rules("a", notes, strings.Join([]string{
			note("all", "ticket.created", "nil"),
			note("empty", "ticket.created", "{}"),
			note("project", "ticket.created", `{ project = "app" }`),
			note("bug", "ticket.created", `{ type = "bug", project = { "WEB", "NEW" } }`),
			note("urgent", "ticket.created", `{ priority = { "high", "urgent" } }`),
			note("effort", "ticket.created", `{ effort = { "low", "high" } }`),
			note("no-effort", "ticket.created", `{ effort = "none", label = "x" }`),
			note("label", "ticket.created", `{ label = "UI" }`),
			note("moved", "ticket.moved", "nil"),
			note("from", "ticket.moved", `{ from = "backlog" }`),
			note("to", "ticket.moved", `{ to = { "todo", "done" } }`),
			note("both", "ticket.moved", `{ from = { "todo", "done" }, to = { "todo", "done" } }`),
			note("deleted", "ticket.deleted", `{ type = "bug" }`),
			note("updated", "ticket.updated", `{ label = "ui" }`),
		}, ""))
		matched := func(do func() error) []string {
			require.NoError(t, do())
			synctest.Wait()
			before := ""
			if last := f.taken(); len(last) > 0 {
				before = last[0].(string)
			}
			out := []string{}
			for _, r := range f.ran(service.RunFilter{}) {
				if r.EventId != f.events("")[len(f.events(""))-1].Id {
					break
				}
				assert.Equal(t, before, r.EntityId)
				assert.Equal(t, api.RunSucceeded, r.Status)
				assert.Equal(t, 1, r.Attempts)
				assert.Equal(t, `{"id":"`+r.EntityId+`"}`, *r.Result)
				assert.NotNil(t, r.DurationMs)
				out = append([]string{r.Rule}, out...)
			}
			return out
		}
		create := func(in api.TicketCreate) func() error {
			return func() error { in.Title = "x"; _, err := f.tickets.Create(t.Context(), in); return err }
		}
		move := func(id, to string, position int) func() error {
			return func() error {
				_, err := f.tickets.Move(t.Context(), id, api.TicketMove{Status: to, Position: &position})
				return err
			}
		}
		assert.Equal(t, []string{"all", "empty"}, matched(create(api.TicketCreate{Project: "WEB"})))
		assert.Equal(t, []string{"all", "empty", "project", "effort"}, matched(create(api.TicketCreate{Project: "APP", Type: new(api.Bug), Effort: new(api.EffortHigh)})))
		assert.Equal(t, []string{"all", "empty", "bug", "urgent", "no-effort", "label"},
			matched(create(api.TicketCreate{Project: "WEB", Type: new(api.Bug), Priority: new(api.High), Labels: &[]string{"x", "ui"}})))
		assert.Equal(t, []string{"moved"}, matched(move("WEB-001", "backlog", 1)), "inside a column")
		assert.Equal(t, []string{"moved", "from", "to"}, matched(move("WEB-001", "todo", 0)))
		assert.Equal(t, []string{"moved", "to", "both"}, matched(move("WEB-001", "done", 0)))
		assert.Equal(t, []string{"moved"}, matched(move("WEB-001", "in_progress", 0)))
		assert.Equal(t, []string{"updated"}, matched(func() error {
			_, err := f.tickets.Update(t.Context(), "WEB-003", api.TicketUpdate{Title: new("y")})
			return err
		}))
		assert.Equal(t, []string{"deleted"}, matched(func() error { return f.tickets.Delete(t.Context(), "WEB-003") }), "the action gets the last state")
	})
}

func TestAutomation_FunctionCondition(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		f.rules("a", notes, `
			local function answer(value) return function(event) return value end end
			local function rule(name, when) ticketer.automation{ name = name, on = "ticket.moved", when = when, run = "test.note" } end
			rule("true", answer(true)) rule("false", answer(false)) rule("nil", answer(nil)) rule("none", function() end)
			rule("zero", answer(0)) rule("text", answer("no"))
			rule("event", function(event) return event.data.to == "done" and event.entity_id == "WEB-001" and event.depth == 0 end)
			rule("looks", function(event) return assert(ticketer.ticket.get(event.entity_id)).title == "Second" end)
			rule("changes", function() return ticketer.ticket.update or ticketer.ticket.move or ticketer.ticket.create or ticketer.webhook
				or ticketer.on or ticketer.timer or ticketer.action or ticketer.config or ticketer.plugin end)`)
		f.move("WEB-001", "done")
		synctest.Wait()
		assert.Equal(t, []string{"true WEB-001 succeeded 1", "zero WEB-001 succeeded 1", "text WEB-001 succeeded 1", "event WEB-001 succeeded 1"}, f.runs())
		f.add("Second")
		f.move("WEB-002", "todo")
		synctest.Wait()
		assert.Contains(t, f.runs(), "looks WEB-002 succeeded 1")
		assert.NotContains(t, strings.Join(f.runs(), "\n"), "changes", "a condition only gets functions that read")
	})
}

func TestAutomation_FailingCondition(t *testing.T) {
	out := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		f.rules("a", notes, note("one", "ticket.created", "nil")+
			note("bad", "ticket.created", `function(e) if e.data.ticket.title == "Private" then error("about " .. e.data.ticket.title) end return true end`)+
			note("two", "ticket.created", "nil"))
		f.add("Private")
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		assert.Equal(t, []string{"one WEB-002 succeeded 1", "bad WEB-002 retrying 1", "two WEB-002 succeeded 1"}, f.runs())
		time.Sleep(4 * time.Hour)
		synctest.Wait()
		assert.Equal(t, []string{"one WEB-002 succeeded 1", "bad WEB-002 failed 10", "two WEB-002 succeeded 1"}, f.runs())
		assert.Contains(t, *f.ran(service.RunFilter{Rule: "bad"})[0].Error, "its condition failed: automations/a.lua:3: about Private")
		assert.Len(t, f.taken(), 2)
		a, err := f.automation.Get(t.Context(), "a")
		require.NoError(t, err)
		assert.Equal(t, api.PluginRunning, a.State, "retries of one event don't stop the file")

		// Five events that fail do. What is left waits for a reload.
		for range 7 {
			f.add("Private")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		a, err = f.automation.Get(t.Context(), "a")
		require.NoError(t, err)
		assert.Equal(t, api.PluginFailed, a.State)
		assert.Contains(t, *a.Error, "stopped until it is reloaded")
		assert.Empty(t, a.Rules)
		_ = f.reloadRules("a", notes, note("one", "ticket.created", "nil")+note("two", "ticket.created", "nil"))
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		for _, r := range f.ran(service.RunFilter{}) {
			if r.Rule == "bad" {
				assert.NotEqual(t, api.RunSucceeded, r.Status)
				assert.NotEqual(t, api.RunRetrying, r.Status)
			} else {
				assert.Equal(t, api.RunSucceeded, r.Status)
				assert.Equal(t, 1, r.Attempts)
			}
		}
		assert.Len(t, f.taken(), 14, "each rule ran once for each event")
	})
	assert.NotContains(t, out.String(), "Private")
}

func TestAutomation_FailingAction(t *testing.T) {
	out := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		f.rules("a", notes, note("before", "ticket.created", "nil")+rule("flaky", "ticket.created", "nil", "test.flaky", "{}")+note("after", "ticket.created", "nil"))
		f.add("Private")
		synctest.Wait()
		assert.Equal(t, []any{"WEB-002", "try WEB-002", "WEB-002"}, f.taken())
		assert.Equal(t, []string{"before WEB-002 succeeded 1", "flaky WEB-002 retrying 1", "after WEB-002 succeeded 1"}, f.runs())
		assert.Equal(t, "secret of Private", *f.ran(service.RunFilter{Status: api.RunRetrying})[0].Error)

		// A later event goes ahead, and the other rules don't run again.
		f.add("Third")
		synctest.Wait()
		assert.Equal(t, []any{"WEB-003", "try WEB-003", "WEB-003"}, f.taken())
		time.Sleep(time.Minute)
		synctest.Wait()
		for _, n := range f.taken() {
			assert.Contains(t, []any{"try WEB-002", "try WEB-003"}, n)
		}
		_, err := f.act(t.Context(), "test.ok", nil)
		require.NoError(t, err)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.ElementsMatch(t, []any{"try WEB-002", "try WEB-003"}, f.taken())
		run := f.ran(service.RunFilter{Rule: "flaky"})[1]
		assert.Equal(t, api.RunSucceeded, run.Status)
		assert.Greater(t, run.Attempts, 2)
		assert.Nil(t, run.Error)
	})
	assert.NotContains(t, out.String(), "Private")
	assert.NotContains(t, out.String(), "secret of")
}

// An action that throws again and again for one event doesn't stop its plugin.
func TestAutomation_GivesUp(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		f.rules("a", notes, rule("throws", "ticket.created", "nil", "test.throw", "nil"))
		f.add("x")
		time.Sleep(4 * time.Hour)
		synctest.Wait()
		assert.Equal(t, []string{"throws WEB-002 failed 10"}, f.runs())
		assert.Equal(t, scripting.StateRunning, f.status("p").State)
	})
}

func TestAutomation_RunsOnce(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		src := note("done", "ticket.created", "nil") + rule("flaky", "ticket.created", "nil", "test.flaky", "nil")
		f.rules("a", notes, src)
		f.add("x")
		synctest.Wait()
		assert.Equal(t, []any{"WEB-002", "try WEB-002"}, f.taken())
		f.comeAgain("a", "3")
		f.halt()
		f.start(safehttp.Options{})
		time.Sleep(time.Second)
		synctest.Wait()
		tries := f.taken()
		assert.NotContains(t, tries, "WEB-002", "the event came again after a restart, and the rule was done with it")
		assert.Contains(t, tries, "try WEB-002")
		assert.Contains(t, f.runs(), "done WEB-002 succeeded 1")

		// If all are done, nothing runs.
		_, err := f.act(t.Context(), "test.ok", nil)
		require.NoError(t, err)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		f.taken()
		before := f.runs()
		f.comeAgain("a", "3")
		// Also not a rule that is new since then.
		require.Nil(t, f.reloadRules("a", notes, src+note("new", "ticket.created", "nil")).Error)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.Empty(t, f.taken())
		assert.Equal(t, before, f.runs())
	})
}

// A run that the end of the daemon interrupted starts again, since nobody knows
// how far it got.
func TestAutomation_Interrupted(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, `ticketer.action.register("test.slow", function(ticket)
			ticketer.note("began") ticketer.sleep(10) ticketer.note("ended") end)`)
		f.rules("a", []string{"tickets:read", "action:test.slow"}, rule("slow", "ticket.created", "nil", "test.slow", "nil"))
		f.add("x")
		synctest.Wait()
		assert.Equal(t, []string{"slow WEB-002 running 0"}, f.runs())
		f.halt()
		assert.Equal(t, []string{"slow WEB-002 running 0"}, f.runs())
		f.start(safehttp.Options{})
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, []string{"slow WEB-002 succeeded 1"}, f.runs())
		assert.Equal(t, []any{"began", "began", "ended"}, f.taken())
	})
}

func TestAutomation_ReloadWaitsForTheAction(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, `ticketer.action.register("test.slow", function(ticket)
			ticketer.sleep(10) ticketer.note(ticket.id) end)`)
		permissions := []string{"tickets:read", "action:test.slow"}
		src := rule("slow", "ticket.created", "nil", "test.slow", "nil") + rule("next", "ticket.created", "nil", "test.slow", "nil")
		f.rules("a", permissions, src)
		f.add("x")
		synctest.Wait()
		began := time.Now()
		require.Nil(t, f.reloadRules("a", permissions, src).Error)
		assert.Equal(t, 10*time.Second, time.Since(began))
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, []string{"slow WEB-002 succeeded 1", "next WEB-002 succeeded 1"}, f.runs())
		assert.Len(t, f.taken(), 2, "nothing ran twice")

		// Disabling doesn't wait.
		f.add("y")
		synctest.Wait()
		began = time.Now()
		_, err := f.automation.Disable(t.Context(), "a")
		require.NoError(t, err)
		assert.Zero(t, time.Since(began))
		assert.Equal(t, []string{"slow WEB-003 cancelled 0", "next WEB-003 cancelled 0"}, f.runs()[2:])
	})
}

func TestAutomation_ChangedWhileRetrying(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		var src string
		for _, name := range []string{"changed", "renamed", "removed", "unmet", "other"} {
			src += rule(name, "ticket.created", "nil", "test.flaky", "nil")
		}
		f.rules("a", notes, src)
		f.add("x")
		synctest.Wait()
		assert.Len(t, f.taken(), 5)
		require.Nil(t, f.reloadRules("a", notes, rule("changed", "ticket.created", "nil", "test.note", `{ add = "!" }`)+
			note("new-name", "ticket.created", "nil")+note("unmet", "ticket.created", `{ type = "bug" }`)+note("other", "ticket.deleted", "nil")).Error)
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, []any{"WEB-002!"}, f.taken())
		assert.Equal(t, []string{
			"changed WEB-002 succeeded 2", "renamed WEB-002 cancelled 1", "removed WEB-002 cancelled 1", "unmet WEB-002 cancelled 1", "other WEB-002 cancelled 1",
		}, f.runs())
		runs := f.ran(service.RunFilter{})
		assert.Equal(t, "the rule was changed or removed before this was done", *runs[2].Error)
		assert.Equal(t, "the rule's condition was no longer met", *runs[1].Error)
		assert.Equal(t, "test.note", runs[4].Action)
	})
}

func TestAutomation_Disabled(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		src := note("n", "ticket.created", "nil") + rule("flaky", "ticket.created", "nil", "test.flaky", "nil")
		f.writeRules("a", notes, src)
		require.NoError(t, f.files.Reload(t.Context()))
		f.add("before it is enabled")
		synctest.Wait()
		assert.Empty(t, f.runs())
		f.rules("a", notes, src)
		f.add("x")
		synctest.Wait()
		assert.Equal(t, []string{"n WEB-003 succeeded 1", "flaky WEB-003 retrying 1"}, f.runs())

		a, err := f.automation.Disable(t.Context(), "a")
		require.NoError(t, err)
		assert.Equal(t, api.PluginDisabled, a.State)
		assert.Equal(t, []string{"n WEB-003 succeeded 1", "flaky WEB-003 cancelled 1"}, f.runs())
		f.taken()
		f.add("while it is disabled")
		f.halt()
		f.start(safehttp.Options{})
		require.NoError(t, f.files.Settled(t.Context()))
		time.Sleep(time.Hour)
		synctest.Wait()
		f.enableRules("a")
		f.add("after")
		synctest.Wait()
		assert.Equal(t, []any{"WEB-005", "try WEB-005"}, f.taken(), "what happened meanwhile is not made up for")

		// But what happens while the daemon is away is.
		f.halt()
		f.add("while it was away")
		f.start(safehttp.Options{})
		synctest.Wait()
		assert.Contains(t, f.runs(), "n WEB-006 succeeded 1")

		// A file that is gone.
		require.NoError(t, os.Remove(filepath.Join(f.dir, "automations/a.lua")))
		_, err = f.automation.ReloadAll(t.Context())
		require.NoError(t, err)
		assert.NotContains(t, strings.Join(f.runs(), "\n"), "retrying")
		f.add("while it is gone")
		f.writeRules("a", notes, src)
		_, err = f.automation.ReloadAll(t.Context())
		require.NoError(t, err)
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.NotContains(t, strings.Join(f.runs(), "\n"), "WEB-007")
	})
}

func TestAutomation_AsksForMore(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		src := rule("assign", "ticket.created", "nil", "ticket.update", `{ assignee = "ada" }`)
		f.writeRules("a", editor, `ticketer.note("ran")`+"\n"+src)
		a, err := f.automation.ReloadAll(t.Context())
		require.NoError(t, err)
		assert.Equal(t, api.PluginDisabled, a[0].State)
		assert.Equal(t, editor, a[0].Permissions)
		assert.Empty(t, a[0].Rules)
		assert.Empty(t, f.taken(), "nothing runs before it is enabled")
		for _, wrong := range [][]string{{}, reader, all} {
			_, err := f.automation.Enable(t.Context(), "a", api.PluginEnable{Permissions: wrong})
			assert.ErrorContains(t, err, "asks for other permissions than you were shown")
		}
		assert.Empty(t, f.taken())
		require.Equal(t, api.PluginRunning, f.enableRules("a").State)

		after := f.reloadRules("a", append([]string{"projects:read"}, editor...), src)
		assert.Equal(t, api.PluginNeedsPermission, after.State)
		f.add("x")
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Empty(t, f.runs())
		f.enableRules("a")
		synctest.Wait()
		assert.Equal(t, []string{"assign WEB-002 succeeded 1"}, f.runs(), "it wasn't disabled, so nothing is missed")

		// Plugins and automations with the same name have nothing to do with each other.
		f.write("plugins/a.lua", declare(editor))
		assert.Equal(t, scripting.StateDisabled, f.status("a").State)
	})
}

// Whatever a rule does, it needs the permission for it. A file that lacks one
// isn't loaded, or its condition fails.
func TestAutomation_Permissions(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", editor, `ticketer.action.register("test.edit", function(ticket)
			ticketer.note("edited") assert(ticketer.ticket.update(ticket.id, { title = "x" })) end)`)
		for i, tt := range []struct {
			permissions []string
			src, want   string
		}{
			{without("tickets:read"), note("r", "ticket.created", "nil"), "tickets:read"},
			{without("tickets:read"), rule("r", "ticket.created", "nil", "webhook.post", `{ url = "http://a.example.com" }`), "tickets:read"},
			{without("projects:read"), rule("r", "column.created", "nil", "webhook.post", `{ url = "http://a.example.com" }`), "projects:read"},
			{reader, rule("r", "ticket.created", "nil", "ticket.update", `{ assignee = "a" }`), "tickets:write"},
			{reader, rule("r", "ticket.created", "nil", "ticket.move", `{ status = "done" }`), "tickets:write"},
			{all, rule("r", "ticket.created", "nil", "webhook.post", `{ url = "https://a.example.com/x" }`), "network:a.example.com"},
			{append([]string{"network:b.example.com", "network:a.example.com:8080"}, all...), rule("r", "ticket.created", "nil", "webhook.post", `{ url = "https://a.example.com/x" }`), "network:a.example.com"},
			{append([]string{"network:a.example.com"}, all...), rule("r", "ticket.created", "nil", "webhook.post", `{ url = "https://a.example.com:8080/x" }`), "network:a.example.com:8080"},
			{all, rule("r", "ticket.created", "nil", "test.edit", "nil"), "action:test.edit"},
			{append([]string{"action:test.other"}, all...), rule("r", "ticket.created", "nil", "test.edit", "nil"), "action:test.edit"},
		} {
			name := fmt.Sprintf("a%d", i)
			f.writeRules(name, tt.permissions, tt.src)
			a := f.enableRules(name)
			assert.Equal(t, api.PluginFailed, a.State, tt.src)
			require.NotNil(t, a.Error, tt.src)
			assert.Contains(t, *a.Error, fmt.Sprintf(`the automation "%s" has no permission "%s": add it to ticketer.permissions{...}`, name, tt.want))
		}

		for _, permission := range []string{"action:", "action:x y", "action:ticket.move", "action:*", "shell"} {
			f.writeRules("bad", []string{permission}, "")
			a, err := f.automation.Get(t.Context(), "bad")
			require.NoError(t, err)
			assert.Equal(t, api.PluginFailed, a.State, permission)
			_, err = f.automation.Enable(t.Context(), "bad", api.PluginEnable{Permissions: []string{permission}})
			assert.Error(t, err)
		}
		_, err := scripting.Plugins.NormalizePermissions([]string{"action:test.edit"})
		assert.Error(t, err, "only automations can have it")

		base, permission := "http://127.0.0.1:1", "network:127.0.0.1:1"
		f.rules("peek", []string{"projects:read", permission}, rule("peek", "project.created", `function() return ticketer.ticket.list() end`, "webhook.post", `{ url = "`+base+`" }`))
		_, err = f.projects.Create(t.Context(), api.ProjectCreate{Key: "APP", Name: "App"})
		require.NoError(t, err)
		synctest.Wait()
		run := f.ran(service.RunFilter{})[0]
		assert.Equal(t, api.RunRetrying, run.Status)
		assert.Contains(t, *run.Error, `has no permission "tickets:read"`)
		assert.Empty(t, f.taken(), "the plugin's action never ran")
	})
}

func TestAutomation_Mistakes(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		created := func(when string) string { return note("r", "ticket.created", when) }
		moved := func(when string) string { return note("r", "ticket.moved", when) }
		update := func(config string) string { return rule("r", "ticket.created", "nil", "ticket.update", config) }
		for i, tt := range []struct{ src, want string }{
			{`ticketer.automation()`, "argument 1 of ticketer.automation must be a table"},
			{`ticketer.automation{ on = "ticket.created", run = "test.note" }`, "a rule needs a name"},
			{note("a b", "ticket.created", "nil"), "a rule needs a name"},
			{created("nil") + created("nil"), `two rules with the name "r"`},
			{`for i = 1, 101 do ticketer.automation{ name = "r" .. i, on = "ticket.created", run = "test.note" } end`, "at most 100 rules"},
			{`ticketer.automation{ name = "r", on = "ticket.created", run = "test.note", wen = {} }`, `the rule "r": there is no field "wen"`},
			{note("r", "ticket.mooved", "nil"), `on is "ticket.mooved", and there is no such event; there are [ticket.created`},
			{`ticketer.automation{ name = "r", run = "test.note" }`, `on is "", and there is no such event`},
			{created(`"x"`), "when must be a table with names, or a function"},
			{created(`{ "x" }`), "when must be a table with names, or a function"},
			{created(`{ status = "todo" }`), `when: there is no field "status", only effort, from, label, priority, project, to, type`},
			{created(`{ to = "done" }`), "to only works with [ticket.moved], and never with ticket.created"},
			{created(`{ from = "done" }`), "from only works with [ticket.moved]"},
			{created(`{ type = "feature" }`), `type can never be "feature"`},
			{created(`{ priority = { "high", "huge" } }`), `priority can never be "huge"`},
			{created(`{ effort = "urgent" }`), `effort can never be "urgent"`},
			{created(`{ label = "a, b" }`), `label can never be "a, b"`},
			{created(`{ project = "" }`), `project can never be ""`},
			{created(`{ project = {} }`), "project must be a text, or a list of texts"},
			{created(`{ project = 1 }`), "project must be a text, or a list of texts"},
			{moved(`{ from = "done", to = { "done" } }`), "the same column"},
			{rule("r", "project.created", `{ type = "bug" }`, "webhook.post", "nil"), "type only works with [ticket.created"},
			{rule("r", "project.created", "nil", "test.note", "nil"), "test.note needs a ticket"},
			{rule("r", "ticket.deleted", "nil", "ticket.move", `{ status = "done" }`), "ticket.move needs a ticket, so it works with [ticket.created ticket.updated ticket.moved], and not with ticket.deleted"},
			{rule("r", "column.created", "nil", "ticket.update", `{ title = "x" }`), "ticket.update needs a ticket"},
			{`ticketer.automation{ name = "r", on = "ticket.created" }`, "run must be the name of an action"},
			{rule("r", "ticket.created", "nil", "ticket.delete", "nil"), `there is no action "ticket.delete"; Ticketer has ticket.move, ticket.update and webhook.post`},
			{rule("r", "ticket.created", "nil", "Test Note", "nil"), "lower case letters"},
			{rule("r", "ticket.created", "nil", "test.note", `"x"`), "config must be a table with names"},
			{rule("r", "ticket.created", "nil", "test.note", `{ f = print }`), "a function can't be used here"},
			{rule("r", "ticket.created", "nil", "test.note", `{ x = ("x"):rep(65536) }`), "config is larger than 64 KiB"},
			{update("nil"), "config needs a field to change"},
			{update(`{ asignee = "ada" }`), `config can't have the field "asignee"`},
			{update(`{ assignee = 1 }`), `config has the wrong type of value in the field "assignee"`},
			{update(`{ type = "feature" }`), `there is no type "feature"`},
			{update(`{ priority = "huge" }`), `there is no priority "huge"`},
			{update(`{ effort = "huge" }`), `there is no effort "huge"`},
			{rule("r", "ticket.created", "nil", "ticket.move", "nil"), "config needs the column to move to"},
			{rule("r", "ticket.created", "nil", "ticket.move", `{ status = "done", position = -1 }`), "position can't be negative"},
			{rule("r", "ticket.created", "nil", "webhook.post", "nil"), "config needs the address"},
			{rule("r", "ticket.created", "nil", "webhook.post", `{ url = "x.example.com" }`), "must start with http"},
			{rule("r", "ticket.created", "nil", "webhook.post", `{ url = "http://169.254.169.254/x" }`), "not allowed"},
			{`ticketer.permissions{}`, "must be the first statement of the file"},
		} {
			name := fmt.Sprintf("m%d", i)
			f.writeRules(name, append([]string{"action:test.note", "network:169.254.169.254"}, all...), tt.src)
			a := f.enableRules(name)
			assert.Equal(t, api.PluginFailed, a.State, tt.src)
			require.NotNil(t, a.Error, tt.src)
			assert.Contains(t, *a.Error, tt.want, tt.src)
			assert.Contains(t, *a.Error, "automations/"+name+".lua:", tt.src)
		}

		f.running("p", reader, noter)
		f.rules("late", notes, `ticketer.automation{ name = "late", on = "ticket.created", run = "test.note", when = function()
			ticketer.automation{ name = "later", on = "ticket.created", run = "test.note" } end }`)
		f.add("x")
		synctest.Wait()
		assert.Contains(t, *f.ran(service.RunFilter{})[0].Error, "rules can only be added while the file is loaded")

		// The version that ran goes on.
		a := f.reloadRules("late", notes, "error('oh no')")
		assert.Equal(t, api.PluginRunning, a.State)
		assert.Contains(t, *a.Error, "oh no")
		assert.Len(t, a.Rules, 1)
	})
}

// What a rule names can come and go. The status says what is missing now.
func TestAutomation_Problems(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		problems := func() string {
			list, err := f.automation.List(t.Context())
			require.NoError(t, err)
			var out []string
			for _, r := range list[0].Rules {
				if r.Problem != nil {
					out = append(out, r.Name+": "+*r.Problem)
				}
			}
			return strings.Join(out, "\n")
		}
		_, err := f.projects.Create(t.Context(), api.ProjectCreate{Key: "APP", Name: "App"})
		require.NoError(t, err)
		move := func(name, when, to string) string {
			return rule(name, "ticket.moved", when, "ticket.move", `{ status = "`+to+`" }`)
		}
		f.rules("a", append([]string{"tickets:write"}, notes...), note("action", "ticket.created", "nil")+
			note("project", "ticket.created", `{ project = { "WEB", "NOPE" } }`)+
			note("id", "ticket.created", `{ project = "PROJ-1" }`)+
			note("column", "ticket.moved", `{ project = { "web", "APP" }, to = { "qa", "done" } }`)+
			note("anywhere", "ticket.moved", `{ from = "qa" }`)+
			move("target", `{ project = { "WEB", "APP" } }`, "qa")+move("target2", "nil", "qa")+move("fine", `{ project = "WEB" }`, "done"))
		assert.Equal(t, `action: no running plugin has the action "test.note"
project: no running plugin has the action "test.note"; there is no project with the key "NOPE"
id: no running plugin has the action "test.note"; there is no project with the key "PROJ-1"
column: no running plugin has the action "test.note"; WEB, APP has no column "qa"
anywhere: no running plugin has the action "test.note"; no project has the column "qa"
target: WEB, APP has no column "qa"
target2: no project has the column "qa"`, problems())

		// While the plugin isn't there, the rule waits for it.
		f.add("x")
		synctest.Wait()
		assert.Contains(t, f.runs(), "action WEB-002 retrying 1")
		f.running("z", reader, noter)
		_, err = f.columns.Create(t.Context(), "WEB", api.ColumnCreate{Name: "QA"})
		require.NoError(t, err)
		assert.Equal(t, `project: there is no project with the key "NOPE"
id: there is no project with the key "PROJ-1"
target: APP has no column "qa"`, problems())
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Contains(t, f.runs(), "action WEB-002 succeeded 2")

		// And after its plugin is disabled.
		require.NoError(t, f.manager.Disable(t.Context(), "z"))
		assert.Contains(t, problems(), `action: no running plugin has the action "test.note"`)
	})
}

// Automations and plugins are loaded at the same time. An event that is waiting
// then doesn't fail because the plugin comes second.
func TestAutomation_LoadOrder(t *testing.T) {
	out := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		f.rules("a", notes, note("n", "ticket.created", "nil"))
		f.halt()
		f.write("plugins/p.lua", declare(reader)+"ticketer.sleep(5)\n"+noter)
		f.add("x")
		f.start(safehttp.Options{})
		go f.automation.LogProblems(t.Context())
		time.Sleep(10 * time.Second)
		synctest.Wait()
		assert.Equal(t, []string{"n WEB-002 succeeded 1"}, f.runs())
		assert.NotContains(t, out.String(), "can't work")

		require.NoError(t, f.manager.Disable(t.Context(), "p"))
		f.automation.LogProblems(t.Context())
		assert.Contains(t, out.String(), `automation=a rule=n`)
		assert.Contains(t, out.String(), "can't work")
	})
}

func TestAutomation_TicketActions(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.rules("a", editor,
			rule("assign", "ticket.created", "nil", "ticket.update", `{ assignee = "ada", labels = {} }`)+
				rule("start", "ticket.created", `{ type = "bug" }`, "ticket.move", `{ status = "todo", position = 0 }`)+
				rule("nowhere", "ticket.updated", `{ type = "bug" }`, "ticket.move", `{ status = "nope" }`))
		_, err := f.tickets.Create(t.Context(), api.TicketCreate{Project: "WEB", Title: "x", Type: new(api.Bug), Labels: &[]string{"x"}})
		require.NoError(t, err)
		synctest.Wait()
		ticket, err := f.tickets.Get(t.Context(), "WEB-002")
		require.NoError(t, err)
		assert.Equal(t, "ada", ticket.Assignee)
		assert.Empty(t, ticket.Labels)
		assert.Equal(t, "todo", ticket.Status)
		changes := f.events("3")
		require.Len(t, changes, 2)
		for _, e := range changes {
			assert.Equal(t, "automation:a", e.Origin)
			assert.Equal(t, 1, e.Depth)
		}
		assert.Equal(t, []string{"assign WEB-002 succeeded 1", "start WEB-002 succeeded 1", "nowhere WEB-002 failed 1"}, f.runs(), "no retries for what can't work")
		run := f.ran(service.RunFilter{})[0]
		assert.Contains(t, *run.Error, `Invalid status: "nope"`)
		assert.Nil(t, run.Result)
	})
}

// A ticket that is gone by the time of a retry.
func TestAutomation_TicketGone(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		f.rules("a", notes, rule("flaky", "ticket.created", "nil", "test.flaky", "nil"))
		f.add("x")
		synctest.Wait()
		require.NoError(t, f.tickets.Delete(t.Context(), "WEB-002"))
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, []string{"flaky WEB-002 failed 2"}, f.runs())
		assert.Equal(t, "Ticket not found: WEB-002", *f.ran(service.RunFilter{})[0].Error)
	})
}

func TestAutomation_LoopsEnd(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", editor, `ticketer.action.register("test.longer", function(ticket)
			assert(ticketer.ticket.update(ticket.id, { title = ticket.title .. "!" })) end)`)
		f.rules("a", append([]string{"action:test.longer"}, editor...),
			rule("ping", "ticket.moved", `{ to = "todo" }`, "ticket.move", `{ status = "done" }`)+
				rule("pong", "ticket.moved", `{ to = "done" }`, "ticket.move", `{ status = "todo" }`)+
				rule("longer", "ticket.updated", "nil", "test.longer", "nil"))
		f.move("WEB-001", "todo")
		time.Sleep(time.Hour)
		synctest.Wait()
		moves := f.events("2")
		assert.Len(t, moves, 1+events.MaxDepth)
		assert.Equal(t, events.MaxDepth, moves[len(moves)-1].Depth)
		assert.Equal(t, "pong WEB-001 failed 1", f.runs()[events.MaxDepth])

		_, err := f.tickets.Update(t.Context(), "WEB-001", api.TicketUpdate{Title: new("x")})
		require.NoError(t, err)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		ticket, err := f.tickets.Get(t.Context(), "WEB-001")
		require.NoError(t, err)
		assert.Equal(t, "x"+strings.Repeat("!", events.MaxDepth), ticket.Title, "also by way of a plugin")
	})
}

func TestAutomation_Post(t *testing.T) {
	t.Parallel()
	status := make(chan int, 10)
	base, permission, got := receive(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(<-status) })
	bubble(t, func(t *testing.T, f *fixture) {
		f.rules("a", []string{"tickets:read", "projects:read", permission},
			rule("done", "ticket.moved", `{ to = "done" }`, "webhook.post", `{ url = "`+base+`/done?key=private" }`)+
				rule("project", "project.created", "nil", "webhook.post", `{ url = "`+base+`/project" }`))
		status <- 503
		status <- 204
		f.move("WEB-001", "done")
		time.Sleep(time.Minute)
		synctest.Wait()
		require.Len(t, got, 2)
		r := <-got
		assert.Equal(t, "POST /done?key=private", r.method+" "+r.path)
		assert.Equal(t, r.body, (<-got).body)
		event := f.events("2")[0]
		assert.Contains(t, r.body, `"id":"`+event.Id+`"`)
		assert.Contains(t, r.body, `"title":"First"`)
		assert.Equal(t, "Ticketer/test", r.header.Get("User-Agent"))
		assert.Equal(t, []string{"done WEB-001 succeeded 2"}, f.runs())
		assert.Equal(t, `{"status":204}`, *f.ran(service.RunFilter{})[0].Result)

		status <- 404
		_, err := f.projects.Create(t.Context(), api.ProjectCreate{Key: "APP", Name: "App"})
		require.NoError(t, err)
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Len(t, got, 1, "no retry for what the receiver refuses")
		run := f.ran(service.RunFilter{Rule: "project"})[0]
		assert.Equal(t, api.RunFailed, run.Status)
		assert.Equal(t, "the receiver answered 404", *run.Error)
	})
}

func TestAutomation_History(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter+`
			ticketer.action.register("test.long", function(_, config)
				if config.fail then return nil, ("é"):rep(5000) end
				return ("é"):rep(5000) end)`)
		permissions := append([]string{"action:test.long"}, notes...)
		f.rules("a", permissions, rule("long", "ticket.created", "nil", "test.long", "nil")+rule("fails", "ticket.created", "nil", "test.long", "{ fail = true }"))
		f.rules("b", permissions, note("n", "ticket.moved", "nil"))
		f.add("x")
		synctest.Wait()
		runs := f.ran(service.RunFilter{Automation: "a"})
		require.Len(t, runs, 2)
		assert.LessOrEqual(t, len(*runs[1].Result), 1030)
		assert.LessOrEqual(t, len(*runs[0].Error), 2060)
		assert.Len(t, f.ran(service.RunFilter{Status: api.RunRetrying}), 1)
		assert.Len(t, f.ran(service.RunFilter{Before: runs[0].Id}), 1)
		assert.Len(t, f.ran(service.RunFilter{Limit: new(1)}), 1)
		assert.Empty(t, f.ran(service.RunFilter{Automation: "nope"}))
		_, err := f.automation.Runs(t.Context(), service.RunFilter{Before: "x", Status: "nope", Limit: new(501)})
		var invalid *service.Error
		require.ErrorAs(t, err, &invalid)
		assert.Len(t, invalid.Fields, 3)

		// Only the last 500 finished runs of each automation are kept. The one of an
		// event that still comes again stays, or its rule would run twice.
		require.NoError(t, f.store.Tx(t.Context(), func(q *storage.Queries) error {
			for i := range 600 {
				if _, err := q.CreateAutomationRun(t.Context(), db.CreateAutomationRunParams{
					Automation: "a", Rule: "old", Action: "x", EventID: -int64(i), EventType: "ticket.created", EntityID: "x", Status: "succeeded", CreatedAt: storage.Now(),
				}); err != nil {
					return err
				}
			}
			return nil
		}))
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Len(t, f.ran(service.RunFilter{Automation: "a", Rule: "old", Limit: new(500)}), 500)
		assert.Len(t, f.ran(service.RunFilter{Rule: "long"}), 1, "fails is still to be tried again")

		// Old ones go, but again not while their event can come.
		require.Nil(t, f.reloadRules("a", permissions, rule("long", "ticket.created", "nil", "test.long", "nil")).Error)
		f.move("WEB-001", "done")
		synctest.Wait()
		assert.Len(t, f.ran(service.RunFilter{Automation: "b"}), 1)
		time.Sleep(10 * time.Minute) // until fails is cancelled
		synctest.Wait()
		f.halt() // what is there polls, so a month with it takes long
		time.Sleep(month + time.Hour)
		f.start(safehttp.Options{})
		synctest.Wait()
		assert.Empty(t, f.runs())
	})
}

// A run must outlive its event's retries, however old it is.
func TestAutomation_OldEventsDontRunTwice(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter)
		f.rules("a", notes, note("done", "ticket.created", "nil")+rule("flaky", "ticket.created", "nil", "test.flaky", "nil"))
		f.add("x")
		synctest.Wait()
		f.taken()
		f.halt()
		time.Sleep(2 * month)
		f.start(safehttp.Options{})
		time.Sleep(time.Second)
		synctest.Wait()
		assert.NotContains(t, f.taken(), "WEB-002")
	})
}

// A mistake or a failure in one file is nobody else's problem.
func TestAutomation_FilesAreApart(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("p", reader, noter+`ticketer.on("ticket.created", function() ticketer.note("plugin") end)`)
		f.rules("a", notes, note("n", "ticket.created", `function() error("no") end`))
		f.writeRules("b", notes, "x = = 1")
		f.rules("c", notes, note("n", "ticket.created", "nil"))
		_, err := f.automation.ReloadAll(t.Context())
		require.NoError(t, err)
		f.add("x")
		synctest.Wait()
		assert.ElementsMatch(t, []any{"plugin", "WEB-002"}, f.taken())
		assert.Len(t, f.ran(service.RunFilter{Automation: "a", Status: api.RunRetrying}), 1)
		assert.Len(t, f.ran(service.RunFilter{Automation: "c", Status: api.RunSucceeded}), 1)
	})
}

// The examples in the documentation work as they are, with the plugin and the
// settings that go with them.
func TestAutomationDocumentation(t *testing.T) {
	t.Parallel()
	base, permission, got := receive(t, nil)
	b, err := os.ReadFile(filepath.Join(docs, "automations.md"))
	require.NoError(t, err)
	here := strings.NewReplacer("https://gitlab.com", base, "network:gitlab.com", permission)
	bubble(t, func(t *testing.T, f *fixture) {
		var names []string
		for _, m := range regexp.MustCompile("(?s)```lua\n(.*?)```").FindAllStringSubmatch(string(b), -1) {
			src := here.Replace(toReceiver(m[1], base, permission))
			switch {
			case strings.HasPrefix(src, "return"):
				f.write("config.lua", src)
				require.NoError(t, f.manager.Reload(t.Context()))
			case strings.HasPrefix(src, "ticketer.plugin"):
				f.write("plugins/gitlab.lua", src)
				require.Empty(t, f.enable("gitlab").Error)
			default:
				name := fmt.Sprintf("example-%d", len(names)+1)
				f.write("automations/"+name+".lua", src)
				a := f.enableRules(name)
				require.Equal(t, api.PluginRunning, a.State, "%v\n%s", a.Error, src)
				require.Nil(t, a.Rules[0].Problem)
				names = append(names, name)
			}
		}
		require.Len(t, names, 4)

		_, err := f.tickets.Create(t.Context(), api.TicketCreate{Project: "WEB", Title: "Login: doesn't work!", Type: new(api.Bug)})
		require.NoError(t, err)
		_, err = f.tickets.Create(t.Context(), api.TicketCreate{Project: "WEB", Title: "Story", Type: new(api.Story)})
		require.NoError(t, err)
		for _, id := range []string{"WEB-001", "WEB-002", "WEB-003"} {
			_, err := f.tickets.Update(t.Context(), id, api.TicketUpdate{Priority: new(api.Urgent)})
			require.NoError(t, err)
			synctest.Wait()
		}
		bug, err := f.tickets.Get(t.Context(), "WEB-002")
		require.NoError(t, err)
		assert.Equal(t, "ada", bug.Assignee)
		assert.Equal(t, api.Urgent, bug.Priority)
		story, err := f.tickets.Get(t.Context(), "WEB-003")
		require.NoError(t, err)
		assert.Empty(t, story.Assignee)
		assert.Equal(t, api.High, story.Priority)

		f.move("WEB-002", "todo")
		f.move("WEB-002", "in_progress")
		f.move("WEB-002", "done")
		f.move("WEB-003", "done")
		synctest.Wait()
		require.Len(t, got, 2)
		requests := map[string]string{}
		for range 2 {
			r := <-got
			requests[r.path] = r.body
		}
		assert.JSONEq(t, `{"branch": "web-002-login-doesn-t-work", "ref": "main"}`, requests["/api/v4/projects/12345/repository/branches?private_token=glpat-secret"])
		assert.Contains(t, requests["/done"], `"title":"Story"`)
		for _, r := range f.ran(service.RunFilter{}) {
			assert.Equal(t, api.RunSucceeded, r.Status, "%s: %v", r.Rule, r.Error)
		}
	})
}
