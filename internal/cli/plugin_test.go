//go:build unit

package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// fakePlugin answers with one plugin, and returns what was sent to change it.
func fakePlugin(t *testing.T, plugin string) *[]string {
	t.Helper()
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			body, _ := io.ReadAll(r.Body)
			writes = append(writes, r.URL.Path+" "+string(body))
		}
		_, _ = io.WriteString(w, plugin)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(serverEnv, srv.URL)
	return &writes
}

func TestPluginEnable_Asks(t *testing.T) {
	writes := fakePlugin(t, `{"name":"a","file":"plugins/a.lua","state":"running","granted":["tickets:read"],
		"permissions":["network:[::1]:8080","network:x.example.com","tickets:read","files:`+nasty+`"]}`)
	for _, no := range []string{"n\n", "\n", "", "yep\n"} {
		r := onTerminal(no, "plugin", "enable", "a")
		assert.Equal(t, exitError, r.code)
		assert.Empty(t, r.out)
		assert.True(t, strings.HasPrefix(r.errOut, `The plugin a, plugins/a.lua, asks to:
  - send anything it can read to [::1], on port 8080 (network:[::1]:8080)
  - send anything it can read to x.example.com, on ports 80 and 443 (network:x.example.com)
  - read all tickets, and see each change to them (tickets:read)
  - do something that this version of the command doesn't know (files:[2Jevil1m title)
Whoever can change this file can use what you grant, without you being asked again.
Enable it? [y/N] `), r.errOut)
		assert.Contains(t, r.errOut, "the plugin was not enabled")
	}
	assert.Empty(t, *writes)

	r := onTerminal("y\n", "plugin", "enable", "a")
	assert.Zero(t, r.code, r.errOut)
	assert.Equal(t, "Enabled the plugin a. It may: tickets:read\n", r.out)
	require.Len(t, *writes, 1)
	path, body, _ := strings.Cut((*writes)[0], " ")
	assert.Equal(t, "/api/v1/plugins/a/enable", path)
	var sent struct{ Permissions []string }
	require.NoError(t, json.Unmarshal([]byte(body), &sent))
	assert.Len(t, sent.Permissions, 4, "exactly what was shown")
	assert.Equal(t, "files:\x1b[2Jevil\r\u009b1m\u202e\ntitle", sent.Permissions[3])
}

func TestPluginEnable_BuiltIn(t *testing.T) {
	fakePlugin(t, `{"name":"start-agent","description":"Starts\u001b[2J agents","file":"built-in/start-agent.lua","built_in":true,"state":"disabled","granted":[],"permissions":["agents:start"]}`)
	r := onTerminal("n\n", "plugin", "enable", "start-agent")
	assert.Contains(t, r.errOut, "start-agent: Starts", "what it says about itself")
	assert.NotContains(t, r.errOut, "\x1b[2J")
	assert.Contains(t, r.errOut, `The plugin start-agent, built-in/start-agent.lua, asks to:
  - start a coding agent in the folders of your sources, where it works as you, with your account and your settings (agents:start)
It comes with Ticketer.
Enable it?`)
}

func TestAgentText(t *testing.T) {
	other := api.AgentRun{Status: api.AgentRunStarted, Agent: api.AgentCodex, Command: "cd /code && codex resume th1", CreatedAt: "2026-01-02T03:04:05.000Z"}
	assert.Equal(t, "cd /code && codex resume th1 (Codex, started "+localTime(other.CreatedAt)+")", agentText([]api.AgentRun{other}))
	assert.Empty(t, agentText(nil))
	run := api.AgentRun{Status: api.AgentRunStarted, Agent: api.AgentClaude, Command: "claude attach ab12", Session: "ab12", Model: "opus", Effort: "high", CreatedAt: "2026-01-02T03:04:05.000Z"}
	assert.Equal(t, "claude attach ab12 (Claude opus high, started "+localTime(run.CreatedAt)+")", agentText([]api.AgentRun{run}))
	run.State = api.AgentWorking
	assert.Contains(t, agentText([]api.AgentRun{run}), ", working)")
	run.State, run.EndedAt = api.AgentUnknown, run.CreatedAt
	assert.Contains(t, agentText([]api.AgentRun{run}), ", ended)")
	run.State, run.Error = api.AgentBroken, "claude says: no"
	assert.Contains(t, agentText([]api.AgentRun{run}), ", failed: claude says: no)")
	run.State, run.EndedAt, run.Error = "", "", ""
	run.Purpose = api.AgentRefine
	assert.Contains(t, agentText([]api.AgentRun{run}), "(Claude opus high, started to refine it ")
	run.Model, run.Effort, run.Purpose = "", "", api.AgentWork
	assert.Contains(t, agentText([]api.AgentRun{run}), "(Claude, started ")
	run.Status, run.Error = api.AgentRunFailed, "claude says: no"
	assert.Equal(t, "not started ("+localTime(run.CreatedAt)+"): claude says: no", agentText([]api.AgentRun{run}))
	run.Status = api.AgentRunStarting
	assert.Equal(t, "being started", agentText([]api.AgentRun{run}))
}

func TestPluginEnable_NothingToGrant(t *testing.T) {
	writes := fakePlugin(t, `{"name":"a","file":"plugins/a.lua","state":"running","granted":[],"permissions":[]}`)
	r := onTerminal("y\n", "plugin", "enable", "a")
	assert.Zero(t, r.code, r.errOut)
	assert.Contains(t, r.errOut, "asks for no permissions")
	r = onTerminal("", "plugin", "enable", "a", "--allow", "none")
	assert.Zero(t, r.code)
	assert.Empty(t, r.errOut)
	assert.Equal(t, "Enabled the plugin a. It may: nothing\n", r.out)
	want := `/api/v1/plugins/a/enable {"permissions":[]}`
	assert.Equal(t, []string{want, want}, *writes)

	writes = fakePlugin(t, `{"name":"a","file":"plugins/a.lua","state":"failed","granted":[],"permissions":[],"error":"plugins/a.lua:1: oops"}`)
	r = onTerminal("y\n", "plugin", "enable", "a")
	assert.Equal(t, result{exitError, "", "ticketer: plugins/a.lua:1: oops\n"}, r, "it isn't known what it asks for")
	assert.Empty(t, *writes)
}

func TestScriptName(t *testing.T) {
	assert.Equal(t, "a b.lua", scriptName("/x/a b.lua"))
	assert.Equal(t, "a_b.lua", scriptName("a\nb.lua"))
	assert.Equal(t, strings.Repeat("é", 96)+".lua", scriptName(strings.Repeat("é", 200)+".lua"))
}
