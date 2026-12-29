// Package wire builds the dependency graph and runs the daemon.
package wire

import (
	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/server"
)

// App holds the wired application.
type App struct {
	Server *server.Server
}

// Wire builds repositories → services → handler → server. New domains add
// their repository and service here.
func Wire(cfg config.Config) *App {
	h := handler.NewHandler()
	return &App{Server: server.New(h.Routes(), cfg)}
}
