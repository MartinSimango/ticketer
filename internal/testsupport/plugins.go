package testsupport

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/automation"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/scripting/luaapi"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// Plugins runs plugins and automations on a database. They have no HTTP, and get
// no events: nothing delivers any.
type Plugins struct {
	Manager *scripting.Manager
	// Service and Actions use the Manager.
	Service *service.PluginService
	Actions *service.ActionService
	// Automations use the actions of the Manager.
	Automations *service.AutomationService
	Dir         string // the config directory
}

// NewPlugins starts plugins that stop with the test. A call may take as long as
// timeout. They can use what the other APIs offer too.
func NewPlugins(t testing.TB, store *storage.Store, timeout time.Duration, others ...scripting.API) *Plugins {
	t.Helper()
	p := &Plugins{Dir: t.TempDir()}
	actions, tickets := &scripting.Actions{}, service.NewTicketService(store)
	apis := append([]scripting.API{luaapi.New(luaapi.Services{
		Projects: service.NewProjectService(store), Columns: service.NewColumnService(store), Tickets: tickets, Actions: actions,
	})}, others...)
	p.Manager = scripting.NewManager(scripting.Options{
		Dir: p.Dir, GrantsPath: filepath.Join(t.TempDir(), "plugins.json"), APIs: apis, Limits: scripting.Limits{Timeout: timeout},
	})
	p.Service = service.NewPluginService(p.Manager)
	p.Actions = service.NewActionService(actions, p.Manager, tickets)
	runner := automation.NewRunner(store, events.NewDispatcher(store, time.Hour))
	files := scripting.NewManager(scripting.Options{
		Kind: scripting.Automations, Dir: p.Dir, GrantsPath: filepath.Join(t.TempDir(), "automations.json"),
		APIs: []scripting.API{luaapi.NewForAutomations(luaapi.Services{
			Projects: service.NewProjectService(store), Columns: service.NewColumnService(store), Tickets: tickets, Actions: actions, Plugins: p.Manager,
		}, runner)},
		Limits: scripting.Limits{Timeout: timeout}, Forget: runner.Forget,
	})
	p.Automations = service.NewAutomationService(store, files, runner, actions, p.Manager)
	p.Manager.Start(t.Context())
	t.Cleanup(p.Manager.Stop)
	files.Start(t.Context())
	t.Cleanup(files.Stop)
	require.NoError(t, p.Manager.Reload(t.Context())) // waits for the first load
	return p
}

// Write writes the file of a plugin.
func (p *Plugins) Write(t testing.TB, name, src string) {
	t.Helper()
	WriteFile(t, filepath.Join(p.Dir, "plugins", name+".lua"), src)
}

// Run writes a plugin and enables it with what it asks for. It must load.
func (p *Plugins) Run(t testing.TB, name, src string) {
	t.Helper()
	p.Write(t, name, src)
	s, err := p.Manager.Get(name)
	require.NoError(t, err)
	s, err = p.Manager.Enable(t.Context(), name, s.Permissions)
	require.NoError(t, err)
	require.Equal(t, scripting.StateRunning, s.State, s.Error)
}

// WriteFile writes a file, and makes its directory.
func WriteFile(t testing.TB, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}
