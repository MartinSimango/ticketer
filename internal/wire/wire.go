// Package wire builds the dependency graph and runs the daemon.
package wire

import (
	"net/http"
	"time"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/mcp"
	"github.com/MartinSimango/ticketer/internal/server"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// App holds the wired application.
type App struct {
	Server *server.Server
	Events *events.Dispatcher
}

// Wire builds storage → services → handler → server. New domains add their
// service here, and event consumers go in the call of NewDispatcher.
func Wire(cfg config.Config, store *storage.Store, instance daemon.Instance) *App {
	svc := handler.Services{
		Projects: service.NewProjectService(store),
		Columns:  service.NewColumnService(store),
		Tickets:  service.NewTicketService(store),
		Settings: service.NewSettingsService(cfg),
		Events:   service.NewEventService(store),
		Instance: instance,
	}
	routes := handler.NewHandler(svc, store).Routes()
	agents := mcp.NewHandler(mcp.Services{
		Projects: svc.Projects, Columns: svc.Columns, Tickets: svc.Tickets, Events: svc.Events,
	}, instance.Version)
	return &App{
		Server: server.New(withMCP(agents, routes), cfg),
		Events: events.NewDispatcher(store, time.Duration(cfg.EventRetentionDays)*24*time.Hour),
	}
}

// withMCP adds the MCP endpoint to the API's routes. It isn't a ServeMux
// because that would set the route that the API's requests are logged with.
func withMCP(agents, routes http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == mcp.Path {
			r.Pattern = mcp.Path // for the log
			agents.ServeHTTP(w, r)
			return
		}
		routes.ServeHTTP(w, r)
	})
}
