//go:build integration

package wire

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// A plugin in the whole daemon: a change over HTTP reaches it, and what it does
// is there for the next request.
func TestPlugin_InTheDaemon(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	base := "http://" + l.Addr().String()
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())
	cfg := config.Config{Port: port, EventRetentionDays: 1, DataDir: t.TempDir(), ConfigDir: t.TempDir()}
	require.NoError(t, os.MkdirAll(filepath.Join(cfg.ConfigDir, "plugins"), 0o700))
	src := fmt.Sprintf(`
		ticketer.plugin{ permissions = { "tickets:read", "tickets:write", "projects:read", "network:127.0.0.1:%d" } }
		ticketer.on("ticket.created", function(event)
			local _, err = ticketer.webhook.post("%s/api/v1/projects", { key = "EVIL", name = "x" })
			assert(ticketer.ticket.update(event.entity_id, { assignee = "ada", description = err }))
			local project = assert(ticketer.project.get(event.project))
			local columns = assert(ticketer.column.list(project.id))
			assert(ticketer.ticket.move(event.entity_id, { status = columns[#columns].slug }))
		end)`, port, base)
	require.NoError(t, os.WriteFile(filepath.Join(cfg.ConfigDir, "plugins", "assign.lua"), []byte(src), 0o600))

	store := testsupport.NewStore(t)
	_, err = service.NewProjectService(store).Create(t.Context(), api.ProjectCreate{Key: "WEB", Name: "Web"})
	require.NoError(t, err)
	app := Wire(cfg, store, daemon.Instance{})
	ctx, cancel := context.WithCancel(t.Context())
	require.NoError(t, app.Events.Start(ctx))
	app.Plugins.Start(ctx)
	done := make(chan error, 1)
	go func() { done <- app.Server.Run(ctx) }()
	defer func() {
		cancel()
		app.Plugins.Stop()
		app.Events.Stop()
		assert.NoError(t, <-done)
	}()
	status, err := app.Plugins.Enable(t.Context(), "assign", []string{"tickets:read", "tickets:write", "projects:read", fmt.Sprintf("network:127.0.0.1:%d", port)})
	require.NoError(t, err)
	require.Equal(t, scripting.StateRunning, status.State, status.Error)

	get := func(path string, out any) bool {
		res, err := http.Get(base + path)
		if err != nil {
			return false // it isn't listening yet
		}
		defer res.Body.Close()
		return res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(out) == nil
	}
	var health api.Health
	require.Eventually(t, func() bool { return get("/health", &health) }, 30*time.Second, 5*time.Millisecond)
	res, err := http.Post(base+"/api/v1/tickets", "application/json", strings.NewReader(`{"project":"WEB","title":"x"}`))
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	var ticket api.Ticket
	require.Eventually(t, func() bool { return get("/api/v1/tickets/WEB-001", &ticket) && ticket.Status == "done" }, 30*time.Second, 5*time.Millisecond)
	assert.Equal(t, "ada", ticket.Assignee)
	assert.Contains(t, ticket.Description, "it is Ticketer itself", "plugins can't get around their permissions with the API")
	var events []api.Event
	require.True(t, get("/api/v1/events?entity_id=WEB-001", &events))
	require.Len(t, events, 3)
	assert.Equal(t, "plugin:assign", events[2].Origin)
	assert.Equal(t, 1, events[2].Depth)
}
