// Package wire builds the dependency graph and runs the daemon.
package wire

import (
	"time"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/handler"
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
	h := handler.NewHandler(handler.Services{
		Projects: service.NewProjectService(store),
		Columns:  service.NewColumnService(store),
		Tickets:  service.NewTicketService(store),
		Settings: service.NewSettingsService(cfg),
		Events:   service.NewEventService(store),
		Instance: instance,
	}, store)
	return &App{
		Server: server.New(h.Routes(), cfg),
		Events: events.NewDispatcher(store, time.Duration(cfg.EventRetentionDays)*24*time.Hour),
	}
}
