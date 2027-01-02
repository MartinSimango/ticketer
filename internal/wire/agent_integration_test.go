//go:build integration && !windows

package wire

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiclient "github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// The whole daemon with the plugin start-agent and a stand-in for claude: the
// user moves a ticket, and an agent starts in the folder of its source.
func TestStartAgent_InTheDaemon(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "config")) // not the user's own sessions
	called := filepath.Join(dir, "called")
	claude := filepath.Join(dir, "claude")
	require.NoError(t, os.WriteFile(claude, []byte(`#!/bin/sh
[ "$1" = stop ] && exit
[ "$1" = agents ] && { echo '[{"id":"ab12","state":"working"}]'; exit; }
echo "$PWD $*" >> "`+called+`"
sleep 5 & # as the background service does, it keeps what it inherited
echo "  claude attach ab12   open in this terminal"
`), 0o755))
	cfg := config.Config{Port: port, EventRetentionDays: 1, DataDir: t.TempDir(), ConfigDir: t.TempDir(), Agents: map[string]string{"claude": claude}}
	require.NoError(t, os.WriteFile(filepath.Join(cfg.ConfigDir, "config.lua"),
		[]byte(`return { ["start-agent"] = { agent = "claude", projects = { "WEB" }, low = { model = "haiku" } }, refine = { agent = "claude", projects = { "WEB" } } }`), 0o600))

	app := Wire(cfg, testsupport.NewStore(t), daemon.Instance{})
	ctx, cancel := context.WithCancel(t.Context())
	require.NoError(t, app.Events.Start(ctx))
	require.NoError(t, app.Agents.Start(ctx))
	app.Plugins.Start(ctx)
	done := make(chan error, 1)
	go func() { done <- app.Server.Run(ctx) }()
	defer func() {
		cancel()
		app.Plugins.Stop()
		app.Agents.Stop()
		app.Events.Stop()
		assert.NoError(t, <-done)
	}()
	c, err := apiclient.New("http://" + l.Addr().String())
	require.NoError(t, err)
	require.Eventually(t, func() bool { _, err := c.ListProjects(ctx); return err == nil }, 30*time.Second, 5*time.Millisecond)
	_, err = c.CreateProject(ctx, api.ProjectCreate{Key: "WEB", Name: "Web"})
	require.NoError(t, err)
	code, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	_, err = c.CreateSource(ctx, "WEB", api.SourceCreate{Path: code, Name: new("Code")})
	require.NoError(t, err)
	status, err := app.Plugins.Enable(ctx, "start-agent", []string{"agents:start", "tickets:read"})
	require.NoError(t, err)
	require.Equal(t, scripting.StateRunning, status.State, status.Error)

	_, err = c.CreateTicket(ctx, api.TicketCreate{Project: "WEB", Title: "x", Effort: new(api.EffortLow)})
	require.NoError(t, err)
	last := func(status api.AgentRunStatus) (run api.AgentRun) {
		require.Eventually(t, func() bool {
			runs, err := c.ListAgentRuns(ctx, api.ListAgentRunsParams{Project: new("WEB")})
			require.NoError(t, err)
			if len(runs) > 0 {
				run = runs[0]
			}
			return run.Status == status
		}, 20*time.Second, 5*time.Millisecond)
		return run
	}
	move := func(to string) {
		_, err := c.MoveTicket(ctx, "WEB-001", api.TicketMove{Status: to})
		require.NoError(t, err)
	}
	move("in_progress")
	run := last(api.AgentRunStarted)
	assert.Equal(t, []string{"WEB-001", "plugin:start-agent", "haiku", "ab12", code}, []string{run.Ticket, run.StartedBy, run.Model, run.Session, run.Folder})
	b, err := os.ReadFile(called)
	require.NoError(t, err)
	assert.Contains(t, string(b), code+" --bg --name WEB-001 --worktree WEB-001 --model haiku -- Work on the ticket WEB-001")

	move("todo")
	move("in_progress")
	assert.Contains(t, last(api.AgentRunFailed).Error, "still at work on this ticket")

	// The one at work shows all the same, and only the user can stop it.
	working, err := c.ListAgentRuns(ctx, api.ListAgentRunsParams{Project: new("WEB"), Active: new(true)})
	require.NoError(t, err)
	require.Len(t, working, 1)
	assert.Equal(t, run.Id, working[0].Id)
	stopped, err := c.StopAgentRun(ctx, run.Id)
	require.NoError(t, err)
	assert.Equal(t, api.AgentStopped, stopped.State)
	_, err = c.StopAgentRun(ctx, run.Id)
	assert.ErrorContains(t, err, "isn't at work on WEB-001 any more")

	// Refining costs the user money too: an agent can't start it with the plugin's
	// action, and the user can.
	status, err = app.Plugins.Enable(ctx, "refine", []string{"agents:start", "tickets:read"})
	require.NoError(t, err)
	require.Equal(t, scripting.StateRunning, status.State, status.Error)
	_, err = c.CreateTicket(ctx, api.TicketCreate{Project: "WEB", Title: "y"})
	require.NoError(t, err)
	agent, err := sdk.NewClient(&sdk.Implementation{Name: "agent"}, nil).Connect(ctx, &sdk.StreamableClientTransport{Endpoint: "http://" + l.Addr().String() + "/mcp"}, nil)
	require.NoError(t, err)
	defer func() { _ = agent.Close() }()
	result, err := agent.CallTool(ctx, &sdk.CallToolParams{Name: "run_action", Arguments: map[string]any{"action": "refine.start", "id": "WEB-002"}})
	require.NoError(t, err)
	require.True(t, result.IsError)
	assert.Contains(t, result.Content[0].(*sdk.TextContent).Text, "an agent can't start another one")
	runs, err := c.ListAgentRuns(ctx, api.ListAgentRunsParams{Ticket: new("WEB-002")})
	require.NoError(t, err)
	assert.Empty(t, runs)

	_, err = c.RunAction(ctx, "refine.start", api.ActionRun{Ticket: "WEB-002"})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		b, err := os.ReadFile(called)
		return err == nil && strings.Contains(string(b), "--name WEB-002 refine --restricted")
	}, 20*time.Second, 5*time.Millisecond)
	b, err = os.ReadFile(called)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"env":{"TICKETER_DATA_DIR":"`+cfg.DataDir+`"}`)
}
