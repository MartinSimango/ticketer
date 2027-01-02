// Package wire builds the dependency graph and runs the daemon.
package wire

import (
	"context"
	"time"

	"github.com/MartinSimango/ticketer/apps/web"
	"github.com/MartinSimango/ticketer/internal/agents"
	"github.com/MartinSimango/ticketer/internal/automation"
	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/mcp"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/scripting/builtin"
	"github.com/MartinSimango/ticketer/internal/scripting/luaapi"
	"github.com/MartinSimango/ticketer/internal/server"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/ui"
	"github.com/MartinSimango/ticketer/internal/webhooks"
)

// App holds the wired application.
type App struct {
	Server   *server.Server
	Events   *events.Dispatcher
	Webhooks *webhooks.Sender
	Agents   *agents.Starter
	Plugins  *scripting.Manager
	// Automations are the files with rules.
	Automations *scripting.Manager
	// LogProblems logs which rules can't work, once all is loaded.
	LogProblems func(ctx context.Context)
}

// Wire builds storage → services → handler → server. New domains add their
// service here, event consumers go in the call of NewDispatcher, and what plugins
// can call goes in the APIs of the scripting manager.
func Wire(cfg config.Config, store *storage.Store, instance daemon.Instance) *App {
	retention := time.Duration(cfg.EventRetentionDays) * 24 * time.Hour
	client := safehttp.New(safehttp.Options{OwnPort: cfg.Port})
	hooks := webhooks.NewSender(store, client, instance.Version, retention)
	dispatcher := events.NewDispatcher(store, retention, hooks)
	svc := handler.Services{
		Projects: service.NewProjectService(store),
		Columns:  service.NewColumnService(store),
		Sources:  service.NewSourceService(store),
		Tickets:  service.NewTicketService(store),
		Settings: service.NewSettingsService(cfg),
		Events:   service.NewEventService(store),
		Streams:  service.NewEventStreamService(store, dispatcher),
		Webhooks: service.NewWebhookService(store, client, hooks),
		Instance: instance,
	}
	svc.Agents = service.NewAgentService(store)
	svc.Questions = service.NewQuestionService(store)
	starter := agents.NewStarter(store, agents.Options{
		Tickets: svc.Tickets, Sources: svc.Sources, Columns: svc.Columns, Questions: svc.Questions, DataDir: cfg.DataDir, Programs: cfg.Agents,
	})
	svc.Starter = starter
	actions := &scripting.Actions{}
	lua := luaapi.New(luaapi.Services{
		Projects: svc.Projects, Columns: svc.Columns, Tickets: svc.Tickets, Events: dispatcher, Actions: actions, Agents: starter,
		HTTP: safehttp.New(safehttp.Options{OwnPort: cfg.Port, Timeout: luaapi.HTTPTimeout}), UserAgent: "Ticketer/" + instance.Version,
	})
	plugins := scripting.NewManager(scripting.Options{Dir: cfg.ConfigDir, GrantsPath: cfg.PluginsPath(), BuiltIn: builtin.Plugins, APIs: []scripting.API{lua}})
	svc.Plugins = service.NewPluginService(plugins)
	svc.Actions = service.NewActionService(actions, plugins, svc.Tickets)
	runner := automation.NewRunner(store, dispatcher)
	rules := luaapi.NewForAutomations(luaapi.Services{
		Projects: svc.Projects, Columns: svc.Columns, Tickets: svc.Tickets, Actions: actions, Plugins: plugins,
		HTTP: client, UserAgent: "Ticketer/" + instance.Version,
	}, runner)
	automations := scripting.NewManager(scripting.Options{
		Kind: scripting.Automations, Dir: cfg.ConfigDir, GrantsPath: cfg.AutomationsPath(), APIs: []scripting.API{rules}, Forget: runner.Forget,
	})
	svc.Automations = service.NewAutomationService(store, automations, runner, actions, plugins)
	routes := handler.NewHandler(svc, store).Routes()
	// Not svc.Plugins or svc.Automations: agents must not be able to give themselves permissions.
	// Of svc.Sources, they only get List, and of svc.Questions nothing that answers or approves.
	tools := mcp.NewHandler(mcp.Services{
		Projects: svc.Projects, Columns: svc.Columns, Sources: svc.Sources, Tickets: svc.Tickets, Questions: svc.Questions, Events: svc.Events, Actions: svc.Actions,
	}, instance.Version)
	return &App{
		Server:      server.New(route(routes, tools, ui.New(web.Files(), web.SecurityHeaders)), cfg),
		Events:      dispatcher,
		Webhooks:    hooks,
		Agents:      starter,
		Plugins:     plugins,
		Automations: automations,
		LogProblems: svc.Automations.LogProblems,
	}
}
