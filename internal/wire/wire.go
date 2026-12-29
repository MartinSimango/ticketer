// Package wire builds the dependency graph and runs the daemon.
package wire

import (
	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/server"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// App holds the wired application.
type App struct {
	Server *server.Server
}

// Wire builds storage → services → handler → server. New domains add their
// service here.
func Wire(cfg config.Config, store *storage.Store) *App {
	h := handler.NewHandler(handler.Services{
		Projects: service.NewProjectService(store),
		Columns:  service.NewColumnService(store),
		Tickets:  service.NewTicketService(store),
		Settings: service.NewSettingsService(cfg),
	}, store)
	return &App{Server: server.New(h.Routes(), cfg)}
}
