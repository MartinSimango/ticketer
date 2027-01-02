//go:build unit

package luaapi_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/agents"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

// agentRequests notes which agents were asked for, and starts none.
type agentRequests struct {
	mu   sync.Mutex
	list []string
	fail error
}

func (a *agentRequests) Request(_ context.Context, c agents.Cause, r agents.Request) (*api.AgentRun, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fail != nil {
		return nil, a.fail
	}
	a.list = append(a.list, fmt.Sprintf("%s event=%s %+v", c.Origin, c.Event, r))
	return &api.AgentRun{Id: "9", Ticket: r.Ticket, Folder: "/secret"}, nil
}

// Resume knows an agent on WEB-001 only.
func (a *agentRequests) Resume(_ context.Context, c agents.Cause, ticket string) (*api.AgentRun, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fail != nil {
		return nil, a.fail
	}
	if ticket != "WEB-001" {
		return nil, nil
	}
	a.list = append(a.list, fmt.Sprintf("%s event=%s resume %s", c.Origin, c.Event, ticket))
	return &api.AgentRun{Id: "9", Ticket: ticket, Folder: "/secret"}, nil
}

func (a *agentRequests) taken() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := a.list
	a.list = nil
	return list
}

func TestStartAgent(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		start := []string{"agents:start", "tickets:read"}
		f.running("a", start, `ticketer.on("ticket.created", function(e)
			ticketer.note(ticketer.agent.start{ agent = "claude", ticket = e.entity_id, model = "opus", effort = "max", permission_mode = "plan", worktree = true })
		end)`)
		f.add("x")
		synctest.Wait()
		assert.Equal(t, []string{"plugin:a event=3 {Ticket:WEB-002 Agent:claude Model:opus Effort:max PermissionMode:plan Worktree:true Refine:false Graphify:false}"}, f.agents.taken())
		assert.Equal(t, []any{map[string]any{"id": "9", "ticket": "WEB-002"}}, f.taken(), "nothing about folders")

		s := f.run("b", []string{"tickets:read", "tickets:write"}, `ticketer.agent.start{ agent = "claude", ticket = "WEB-001" }`)
		assert.Contains(t, s.Error, `has no permission "agents:start"`)
		for src, want := range map[string]string{
			`ticketer.agent.start()`:               "must be a table",
			`ticketer.agent.start{}`:               "needs the ticket's id",
			`ticketer.agent.start{ ticket = "W" }`: "needs its kind in the field agent: claude, codex, opencode, gemini, copilot, cursor",
			`ticketer.agent.start{ agent = "claude", ticket = "W", command = "sh" }`:                        `can't have the field "command"`,
			`ticketer.agent.start{ agent = "claude", ticket = "W", model = "-x" }`:                          `can't have the model`,
			`ticketer.agent.start{ agent = "claude", ticket = "W", permission_mode = "bypassPermissions" }`: "nobody watches",
			`ticketer.agent.start{ agent = "claude", ticket = "W", refine = true, worktree = true }`:        "can only read",
			`ticketer.agent.start{ agent = "claude", ticket = "W", graphify = true }`:                       "only with refine",
		} {
			assert.Contains(t, f.run("c", start, src).Error, want, src)
		}
		f.running("r", start, `ticketer.note(ticketer.agent.resume("WEB-001"), ticketer.agent.resume("WEB-002"))`)
		assert.Equal(t, []string{"plugin:r event= resume WEB-001"}, f.agents.taken())
		assert.Equal(t, []any{map[string]any{"id": "9", "ticket": "WEB-001"}, false}, f.taken())

		f.agents.fail = service.NewError(service.CodeNotFound, "Ticket not found: W", nil)
		f.running("d", start, `local _, err = ticketer.agent.start{ agent = "claude", ticket = "W" }  ticketer.note(err)`)
		assert.Equal(t, []any{"Ticket not found: W"}, f.taken())

		_, err := scripting.Automations.NormalizePermissions(start)
		assert.Error(t, err, "rules can't start agents")
	})
}

// The plugin start-agent, which comes with Ticketer.
func TestStartAgentPlugin(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		s := f.status("start-agent")
		assert.Equal(t, scripting.StateDisabled, s.State, "until the user wants it")
		assert.True(t, s.BuiltIn)
		assert.Equal(t, "built-in/start-agent.lua", s.File)
		assert.Equal(t, []string{"agents:start", "tickets:read"}, s.Permissions)
		_, err := f.projects.Create(t.Context(), api.ProjectCreate{Key: "OTHER", Name: "Other"})
		require.NoError(t, err)

		config := func(src string) scripting.Status {
			f.write("config.lua", `return { ["start-agent"] = `+src+` }`)
			require.NoError(t, f.manager.Reload(t.Context()))
			synctest.Wait()
			return f.status("start-agent")
		}
		assert.Contains(t, f.enable("start-agent").Error, "config.lua has to say for which projects")
		for src, want := range map[string]string{
			`{ projects = {} }`:    "for which projects",
			`{ projects = "WEB" }`: "for which projects",
			`{ agent = "codex", projects = { "WEB" }, low = "haiku" }`: `low = { model = "sonnet" }`,
			`{ projects = { "WEB" } }`:                                 "which agent",
			`{ projects = { "WEB" }, none = { agent = "codex" }, low = { agent = "codex" }, medium = { agent = "codex" } }`: "with the effort high",
			`{ projects = { "WEB" }, permission_mode = "plan", none = { agent = "claude" }, low = { agent = "claude" },
				medium = { agent = "claude" }, high = { agent = "claude" } }`: "no agent for all",
		} {
			assert.Contains(t, config(src).Error, want, src)
		}
		s = config(`{ agent = "claude", projects = { "web" }, high = { model = "opus", effort = "high" } }`)
		require.Equal(t, scripting.StateRunning, s.State, s.Error)
		require.Empty(t, s.Error)

		to := func(ctx context.Context, id, column string) []string {
			_, err := f.tickets.Move(ctx, id, api.TicketMove{Status: column})
			require.NoError(t, err)
			synctest.Wait()
			return f.agents.taken()
		}
		me := t.Context()
		assert.Empty(t, to(me, "WEB-001", "todo"))
		got := to(me, "WEB-001", "in_progress")
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "{Ticket:WEB-001 Agent:claude Model: Effort: PermissionMode: Worktree:true Refine:false Graphify:false}", "an effort that isn't set means the user's settings")
		f.add("Second")
		_, err = f.tickets.Update(me, "WEB-002", api.TicketUpdate{Effort: new(api.EffortHigh)})
		require.NoError(t, err)
		got = to(me, "WEB-002", "in_progress")
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "{Ticket:WEB-002 Agent:claude Model:opus Effort:high PermissionMode: Worktree:true Refine:false Graphify:false}")

		// Another agent for one effort doesn't get the permission_mode of the rest.
		f.write("config.lua", `return { ["start-agent"] = { agent = "claude", projects = { "WEB" }, permission_mode = "auto",
			high = { agent = "codex" } } }`)
		require.NoError(t, f.manager.Reload(t.Context()))
		synctest.Wait()
		to(me, "WEB-002", "todo")
		got = to(me, "WEB-002", "in_progress")
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "{Ticket:WEB-002 Agent:codex Model: Effort: PermissionMode: Worktree:true")
		_, err = f.tickets.Move(me, "WEB-002", api.TicketMove{Status: "in_progress", Position: new(0)})
		require.NoError(t, err)
		synctest.Wait()
		assert.Empty(t, f.agents.taken(), "a move inside the column")

		for _, origin := range []string{events.OriginMCP, "plugin:x", "automation:x", "script"} {
			to(me, "WEB-001", "todo")
			assert.Empty(t, to(events.WithOrigin(me, origin, 0), "WEB-001", "in_progress"), origin)
		}
		_, err = f.tickets.Create(me, api.TicketCreate{Project: "OTHER", Title: "x"})
		require.NoError(t, err)
		assert.Empty(t, to(me, "OTHER-001", "in_progress"), "a project that isn't in config.lua")

		s = config(`{ agent = "claude", column = "todo", projects = { "WEB" }, worktree = false, permission_mode = "auto", none = { model = "haiku", permission_mode = "plan" } }`)
		require.Empty(t, s.Error)
		got = to(me, "WEB-001", "todo")
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "Model:haiku Effort: PermissionMode:plan Worktree:false Refine:false Graphify:false}")
		got = to(me, "WEB-002", "todo")
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "Model: Effort: PermissionMode:auto Worktree:false Refine:false Graphify:false}")

		// An agent that asked something goes on after the answers.
		questions := service.NewQuestionService(f.store)
		answer := func(id string) []string {
			asked, err := questions.Ask(events.WithOrigin(me, events.OriginMCP, 0), id, []service.Question{{Question: "Which?"}, {Question: "When?"}})
			require.NoError(t, err)
			_, err = questions.Answer(me, id, []api.Answer{{Question: asked[1].Id, Answer: "Now"}})
			require.NoError(t, err)
			synctest.Wait()
			require.Empty(t, f.agents.taken(), "one is still open")
			_, err = questions.Answer(me, id, []api.Answer{{Question: asked[0].Id, Answer: "That"}})
			require.NoError(t, err)
			synctest.Wait()
			return f.agents.taken()
		}
		got = answer("WEB-001")
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "plugin:start-agent event=")
		assert.Empty(t, answer("WEB-002"), "nobody started one on it")
		to(me, "WEB-001", "backlog")
		assert.Empty(t, answer("WEB-001"), "it is in another column by now")
		assert.Empty(t, f.status("start-agent").Error)

		// While it is off, its events wait for it. Nobody wants those agents later.
		to(me, "WEB-001", "backlog")
		require.NoError(t, f.manager.Disable(me, "start-agent"))
		to(me, "WEB-001", "todo")
		time.Sleep(11 * time.Minute)
		require.Empty(t, f.enable("start-agent").Error)
		synctest.Wait()
		assert.Empty(t, f.agents.taken())
	})
}

// A file of the user takes the place of a built-in plugin, without its grants.
func TestBuiltInPlugin_Replaced(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.write("config.lua", `return { ["start-agent"] = { agent = "claude", projects = { "WEB" } } }`)
		require.NoError(t, f.manager.Reload(t.Context()))
		require.Equal(t, scripting.StateRunning, f.enable("start-agent").State)
		f.write("plugins/mine.lua", "ticketer.plugin{ name = \"start-agent\", permissions = { \"agents:start\" } }\nticketer.note(\"mine\")")
		require.NoError(t, f.manager.Reload(t.Context()))
		synctest.Wait()
		s := f.status("start-agent")
		assert.NotEqual(t, scripting.StateRunning, s.State)
		assert.False(t, s.BuiltIn)
		assert.Equal(t, "plugins/mine.lua", s.File)
		assert.Empty(t, f.taken(), "it wasn't enabled")
		list, err := f.manager.List()
		require.NoError(t, err)
		assert.Equal(t, 1, strings.Count(fmt.Sprint(list), "start-agent"), "the built-in one isn't there twice")
		require.Empty(t, f.enable("start-agent").Error)
		assert.Equal(t, []any{"mine"}, f.taken())
	})
}

// The plugin refine, which comes with Ticketer.
func TestRefinePlugin(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		assert.Equal(t, scripting.StateDisabled, f.status("refine").State, "until the user wants it")
		assert.Contains(t, f.enable("refine").Error, "config.lua has to say for which projects")
		_, err := f.projects.Create(t.Context(), api.ProjectCreate{Key: "OTHER", Name: "Other"})
		require.NoError(t, err)
		other, err := f.tickets.Create(t.Context(), api.TicketCreate{Project: "OTHER", Title: "x"})
		require.NoError(t, err)
		f.write("config.lua", `return { refine = { projects = { "WEB" } } }`)
		require.NoError(t, f.manager.Reload(t.Context()))
		assert.Contains(t, f.status("refine").Error, "which agent refines")
		f.write("config.lua", `return { refine = { projects = { "web" }, model = "sonnet", agent = "codex", graphify = true } }`)
		require.NoError(t, f.manager.Reload(t.Context()))
		synctest.Wait()
		s := f.status("refine")
		require.Equal(t, scripting.StateRunning, s.State, s.Error)

		action, err := f.actions.Find("refine.start")
		require.NoError(t, err)
		ticket, err := f.tickets.Get(t.Context(), "WEB-001")
		require.NoError(t, err)
		_, err = action.Run(t.Context(), *ticket, nil)
		require.NoError(t, err)
		assert.Equal(t, []string{"plugin:refine event= {Ticket:WEB-001 Agent:codex Model:sonnet Effort: PermissionMode: Worktree:false Refine:true Graphify:true}"}, f.agents.taken())
		refined := *ticket
		refined.Refined = true
		_, err = action.Run(t.Context(), refined, nil)
		assert.ErrorContains(t, err, "was refined already")
		assert.Empty(t, f.agents.taken())
		_, err = action.Run(t.Context(), refined, map[string]any{"again": true})
		require.NoError(t, err)
		assert.Len(t, f.agents.taken(), 1)
		_, err = action.Run(t.Context(), *other, nil)
		assert.ErrorContains(t, err, "doesn't name OTHER")
		f.agents.fail = service.NewError(service.CodeConflict, "no", nil)
		_, err = action.Run(t.Context(), *ticket, nil)
		assert.ErrorContains(t, err, "no")
		f.agents.fail = nil

		questions := service.NewQuestionService(f.store)
		for _, id := range []string{"WEB-001", other.Id} {
			spec, err := questions.Propose(t.Context(), id, "x")
			require.NoError(t, err)
			_, err = questions.Reject(t.Context(), id, api.SpecReject{Spec: spec.Id, Feedback: "no"})
			require.NoError(t, err)
			synctest.Wait()
		}
		got := f.agents.taken()
		require.Len(t, got, 1)
		assert.Regexp(t, "^plugin:refine event=[0-9]+ resume WEB-001$", got[0])
		assert.Empty(t, f.status("refine").Error)
	})
}
