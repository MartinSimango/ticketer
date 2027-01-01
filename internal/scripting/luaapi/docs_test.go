//go:build unit

package luaapi_test

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

const docs = "../../../docs"

// toReceiver makes a script send to a receiver of the test instead of the host
// that the documentation has.
func toReceiver(src, base, permission string) string {
	return strings.NewReplacer("https://hooks.example.com", base, "network:hooks.example.com", permission).Replace(src)
}

// runOnce starts a script in the documentation that isn't a plugin.
const runOnce = "-- ticketer run"

// examples are the scripts in lua.md and lua-api.md, without those for config.lua: plugins,
// and scripts to run once.
func examples(t *testing.T) (plugins, scripts []string) {
	t.Helper()
	guide, err := os.ReadFile(filepath.Join(docs, "lua.md"))
	require.NoError(t, err)
	reference, err := os.ReadFile(filepath.Join(docs, "lua-api.md"))
	require.NoError(t, err)
	b := append(guide, reference...)
	for _, m := range regexp.MustCompile("(?s)```lua\n(.*?)```").FindAllStringSubmatch(string(b), -1) {
		switch {
		case strings.HasPrefix(m[1], "return"): // config.lua, see TestExamplePlugins
		case strings.HasPrefix(m[1], runOnce):
			scripts = append(scripts, m[1])
		default:
			plugins = append(plugins, m[1])
		}
	}
	require.NotEmpty(t, plugins)
	require.NotEmpty(t, scripts)
	return plugins, scripts
}

// Every example in the documentation loads, and does its work without an error.
func TestDocumentation(t *testing.T) {
	base, permission, got := receive(t, nil)
	out := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		f.add("Second")
		_, err := f.tickets.Update(t.Context(), "WEB-002", api.TicketUpdate{Labels: &[]string{"docs"}, Status: new("todo")})
		require.NoError(t, err)
		f.move("WEB-001", "under_review")
		var names []string
		plugins, scripts := examples(t)
		for i, src := range plugins {
			name := fmt.Sprintf("example-%d", i+1)
			if m := regexp.MustCompile(`name = "([a-z]+)"`).FindStringSubmatch(src); m != nil {
				name = m[1]
			}
			f.write("plugins/"+name+".lua", toReceiver(src, base, permission))
			s := f.enable(name)
			require.Equal(t, scripting.StateRunning, s.State, "%s\n%s", s.Error, src)
			names = append(names, name)
		}

		// Something for each of them to do.
		_, err = f.projects.Create(t.Context(), api.ProjectCreate{Key: "APP", Name: "App"})
		require.NoError(t, err)
		_, err = f.columns.Create(t.Context(), "WEB", api.ColumnCreate{Name: "Blocked"})
		require.NoError(t, err)
		_, err = f.tickets.Create(t.Context(), api.TicketCreate{Project: "WEB", Title: "A  Crash", Type: new(api.Bug)})
		require.NoError(t, err)
		_, err = f.tickets.Update(t.Context(), "WEB-003", api.TicketUpdate{Assignee: new("ada")})
		require.NoError(t, err)
		require.NoError(t, f.tickets.Delete(t.Context(), "WEB-002"))
		time.Sleep(11 * time.Minute)
		synctest.Wait()

		assert.Equal(t, []string{"notify.send=notifier"}, f.owners())
		result, err := f.act(t.Context(), "notify.send", map[string]any{"channel": "#dev"})
		require.NoError(t, err)
		assert.JSONEq(t, `{"channel": "#dev"}`, result)
		for _, src := range scripts {
			first, _, _ := strings.Cut(src, "\n")
			var permissions []string
			for _, m := range regexp.MustCompile(`--allow (\S+)`).FindAllStringSubmatch(first, -1) {
				permissions = append(permissions, m[1])
			}
			out, failure := f.script(permissions, src)
			require.NoError(t, failure, src)
			assert.Contains(t, out[slog.LevelInfo], "WEB-003 A Crash")
		}

		for _, name := range names {
			s := f.status(name)
			assert.Equal(t, scripting.StateRunning, s.State, name)
			assert.Empty(t, s.Error, name)
		}
		crash, err := f.tickets.Get(t.Context(), "WEB-003")
		require.NoError(t, err)
		assert.Equal(t, api.Urgent, crash.Priority)
		assert.Equal(t, "todo", crash.Status)
		assert.Equal(t, "A Crash", crash.Title)
		readme, err := f.tickets.Get(t.Context(), "APP-001")
		require.NoError(t, err)
		assert.Equal(t, "Write a README", readme.Title)
		var paths []string
		for len(got) > 0 {
			r := <-got
			paths = append(paths, r.path)
			if r.path == "/chat" {
				assert.JSONEq(t, `{"channel": "#dev", "text": "WEB-001 is under_review: First"}`, r.body)
			}
		}
		assert.ElementsMatch(t, []string{"/tickets", "/tickets", "/deleted", "/chat"}, paths)
	})
	for _, line := range []string{
		"Ticket not found: NONE-1", "WEB-003 went from backlog to todo", "WEB-002 has priority medium", "Web App: backlog, todo,",
		"Web App has a new column, Blocked", "1 tickets are waiting for a review",
	} {
		assert.Contains(t, out.String(), line)
	}
}

// The reference must not leave out a function, nor name one that isn't there.
func TestDocumentation_IsComplete(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(docs, "lua-api.md"))
	require.NoError(t, err)
	documented := map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^\\| \\[`(ticketer\\.[a-z.]+)\\(").FindAllStringSubmatch(string(b), -1) {
		documented[m[1]] = true
	}
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", nil, `
			local function names(t, prefix)
				for key, value in pairs(t) do
					if type(value) == "table" then names(value, prefix .. key .. ".")
					elseif type(value) == "function" then ticketer.note(prefix .. key) end
				end
			end
			names(ticketer, "ticketer.")`)
		there := map[string]bool{}
		for _, name := range f.taken() {
			there[name.(string)] = true
		}
		for _, other := range []string{"plugin", "note", "sleep", "log.info", "log.warn", "log.error"} { // the test's, or described elsewhere
			delete(there, "ticketer."+other)
		}
		assert.Equal(t, there, documented)
	})
}

// The plugins in docs/plugins do what they say.
func TestExamplePlugins(t *testing.T) {
	base, permission, got := receive(t, nil)
	files, err := os.ReadDir(filepath.Join(docs, "plugins"))
	require.NoError(t, err)
	require.Len(t, files, 2, "test the new one too")
	bubble(t, func(t *testing.T, f *fixture) {
		for _, file := range []string{"announce.lua", "stale/init.lua", "stale/dates.lua"} {
			b, err := os.ReadFile(filepath.Join(docs, "plugins", file))
			require.NoError(t, err)
			f.write("plugins/"+file, toReceiver(string(b), base, permission))
		}
		assert.Contains(t, f.enable("announce").Error, "config.lua has no url for announce")
		f.write("config.lua", fmt.Sprintf(`return { announce = { url = "%s/services/x" }, stale = { days = 0.1 } }`, base))
		require.NoError(t, f.manager.Reload(t.Context()))
		require.Empty(t, f.status("announce").Error)
		require.Empty(t, f.enable("stale").Error)
		labels := func(id string) []string {
			ticket, err := f.tickets.Get(t.Context(), id)
			require.NoError(t, err)
			return ticket.Labels
		}

		_, err := f.tickets.Update(t.Context(), "WEB-001", api.TicketUpdate{Labels: &[]string{"ui"}, Status: new("under_review")})
		require.NoError(t, err)
		f.add("Not under review")
		time.Sleep(2 * time.Hour) // 0.1 days are 2.4 hours
		synctest.Wait()
		assert.Equal(t, []string{"ui"}, labels("WEB-001"))
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		assert.ElementsMatch(t, []string{"ui", "stale"}, labels("WEB-001"))
		assert.Empty(t, labels("WEB-002"))
		assert.Empty(t, got)

		f.move("WEB-001", "done")
		synctest.Wait()
		assert.Equal(t, []string{"ui"}, labels("WEB-001"))
		require.Len(t, got, 1)
		r := <-got
		assert.Equal(t, "/services/x", r.path)
		assert.JSONEq(t, `{"text":"WEB-001 is done: First"}`, r.body)
		assert.Empty(t, f.status("announce").Error)
		assert.Empty(t, f.status("stale").Error)
	})
}

// blocks are the scripts in a page of the documentation.
func blocks(t *testing.T, page string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(docs, page))
	require.NoError(t, err)
	var out []string
	for _, m := range regexp.MustCompile("(?s)```lua\n(.*?)```").FindAllStringSubmatch(string(b), -1) {
		out = append(out, m[1])
	}
	return out
}

// The rules in refine.md start the plugin for the tickets that they promise.
func TestRefineRules(t *testing.T) {
	code := blocks(t, "refine.md")
	require.Len(t, code, 4) // the settings, two rules, and the settings for another agent
	assert.Contains(t, code[3], `agent = "codex"`)
	for i, rule := range code[1:3] {
		bubble(t, func(t *testing.T, f *fixture) {
			f.write("config.lua", code[0])
			require.Empty(t, f.enable("refine").Error)
			f.write("automations/refine.lua", rule)
			require.Nil(t, f.enableRules("refine").Error)
			create := func(origin string, labels ...string) []string {
				ctx := events.WithOrigin(t.Context(), origin, 0)
				_, err := f.tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "x", Labels: &labels})
				require.NoError(t, err)
				synctest.Wait()
				return f.agents.taken()
			}
			assert.Len(t, create(events.OriginAPI, "Rough"), 1)
			assert.Len(t, create(events.OriginAPI), 1-i)
			assert.Len(t, create(events.OriginMCP), 0)
		})
	}
}

// Someone who follows first-automation.md gets what it promises.
func TestFirstAutomation(t *testing.T) {
	rules := blocks(t, "first-automation.md")
	require.Len(t, rules, 2)
	bubble(t, func(t *testing.T, f *fixture) {
		create := func(title string, kind api.TicketType, priority *api.TicketPriority) *api.Ticket {
			ticket, err := f.tickets.Create(t.Context(), api.TicketCreate{Project: "WEB", Title: title, Type: &kind, Priority: priority})
			require.NoError(t, err)
			synctest.Wait()
			ticket, err = f.tickets.Get(t.Context(), ticket.Id)
			require.NoError(t, err)
			return ticket
		}
		f.write("automations/bugs.lua", rules[0])
		require.Nil(t, f.enableRules("bugs").Error)
		assert.Equal(t, api.High, create("The search is slow", api.Bug, nil).Priority)
		assert.Equal(t, api.Medium, create("Not a bug", api.Task, nil).Priority)

		f.write("automations/bugs.lua", rules[0]+"\n"+rules[1])
		a, err := f.automation.Reload(t.Context(), "bugs")
		require.NoError(t, err)
		require.Nil(t, a.Error)
		assert.Equal(t, "todo", create("The shop is down", api.Task, new(api.Urgent)).Status)
		assert.Equal(t, []string{"bugs-are-important WEB-002 succeeded 1", "urgent-goes-to-todo WEB-004 succeeded 1"}, f.runs())
	})
}

// Someone who follows first-plugin.md gets what it promises.
func TestFirstPlugin(t *testing.T) {
	code := blocks(t, "first-plugin.md")
	require.Len(t, code, 6)
	hello, useful, settings, action, whole := code[1], code[2], code[3], code[4], code[5]
	// The changes of step 3, which are too small for a script of their own.
	step3 := strings.Replace(useful, "local function", "local column = ticketer.config.column or \"todo\"\n\nlocal function", 1)
	step3 = strings.Replace(step3, `status = "todo"`, "status = column", 1)
	assert.Equal(t, whole, step3+"\n"+action)

	out := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		f.write("plugins/followup.lua", hello)
		require.Empty(t, f.enable("followup").Error)
		f.add("Hello plugin")
		synctest.Wait()
		assert.Contains(t, out.String(), "New ticket: WEB-002")

		followups := func(column string) (titles []string) {
			list, err := f.tickets.List(t.Context(), service.TicketFilter{Project: "WEB", Status: column})
			require.NoError(t, err)
			for _, ticket := range list {
				if strings.HasPrefix(ticket.Title, "Write a test for") {
					titles = append(titles, ticket.Title)
				}
			}
			return titles
		}
		f.write("plugins/followup.lua", useful)
		require.NoError(t, f.manager.Reload(t.Context()))
		assert.Equal(t, scripting.StateNeedsPermission, f.status("followup").State)
		require.Empty(t, f.enable("followup").Error)
		_, err := f.tickets.Update(t.Context(), "WEB-001", api.TicketUpdate{Type: new(api.Bug)})
		require.NoError(t, err)
		f.move("WEB-001", "done")
		f.move("WEB-002", "done") // not a bug
		synctest.Wait()
		assert.Equal(t, []string{"Write a test for: First"}, followups("todo"))

		f.write("config.lua", settings)
		f.write("plugins/followup.lua", whole)
		require.NoError(t, f.manager.Reload(t.Context()))
		_, err = f.act(t.Context(), "followup.create", nil)
		require.NoError(t, err)
		assert.Len(t, followups("backlog"), 1)
		assert.Empty(t, f.status("followup").Error)
	})
}
