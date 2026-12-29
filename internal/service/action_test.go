//go:build unit

package service_test

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// sleep is ticketer.sleep(seconds) for plugins.
func sleep(*scripting.Plugin) []scripting.Function {
	return []scripting.Function{{Name: "sleep", Call: func(ctx context.Context, args []any) ([]any, error) {
		select {
		case <-time.After(time.Duration(args[0].(float64) * float64(time.Second))):
		case <-ctx.Done():
		}
		return nil, nil
	}}}
}

func code(err error) service.Code {
	if e, ok := err.(*service.Error); ok {
		return e.Code
	}
	return ""
}

func TestActions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := testsupport.NewStore(t)
		store.OneConnection()
		ctx := t.Context()
		_, err := service.NewProjectService(store).Create(ctx, api.ProjectCreate{Key: "WEB", Name: "Web"})
		require.NoError(t, err)
		_, err = service.NewTicketService(store).Create(ctx, api.TicketCreate{Project: "WEB", Title: "One"})
		require.NoError(t, err)
		f := testsupport.NewPlugins(t, store, 20*time.Second, sleep)
		synctest.Wait()
		run := func(name string, config map[string]any) (*api.ActionResult, error) {
			return f.Actions.Run(ctx, name, api.ActionRun{Ticket: "web-001", Config: &config})
		}
		assert.Equal(t, []api.Action{}, f.Actions.List())

		f.Run(t, "x", `
			ticketer.plugin{ permissions = { "tickets:read" } }
			ticketer.action.register("x.echo", function(ticket, config) return config end)
			ticketer.action.register("x.fail", function() return nil, "it can't" end)
			ticketer.action.register("x.sleep", function(_, config) ticketer.sleep(config.seconds) end)`)
		assert.Equal(t, []api.Action{{Name: "x.echo", Plugin: "x"}, {Name: "x.fail", Plugin: "x"}, {Name: "x.sleep", Plugin: "x"}}, f.Actions.List())

		_, err = run("x.echo", map[string]any{"a": strings.Repeat("x", 64<<10)})
		assert.Equal(t, service.CodeValidationFailed, code(err))
		_, err = run("x.nope", nil)
		assert.Equal(t, service.CodeNotFound, code(err))
		_, err = f.Actions.Run(ctx, "x.echo", api.ActionRun{Ticket: "WEB-009"})
		assert.Equal(t, service.CodeNotFound, code(err))
		_, err = run("x.fail", nil)
		assert.Equal(t, &service.Error{Code: service.CodeScriptFailed, Message: "The action x.fail failed: it can't"}, err)
		_, err = run("x.sleep", map[string]any{"seconds": 60})
		assert.Equal(t, service.CodeScriptFailed, code(err))
		assert.ErrorContains(t, err, "stopped after 20s")
		out, err := run("x.echo", map[string]any{"a": 1})
		require.NoError(t, err, "the plugin goes on")
		assert.Equal(t, "WEB-001", out.Ticket)

		// Waiting counts too, so that a client gets an answer before it gives up.
		slow := func(seconds int) <-chan error {
			done := make(chan error, 1)
			go func() {
				_, err := run("x.sleep", map[string]any{"seconds": seconds})
				done <- err
			}()
			synctest.Wait()
			return done
		}
		first, second := slow(19), slow(19)
		began := time.Now()
		assert.NoError(t, <-first)
		err = <-second
		assert.Equal(t, service.CodeUnavailable, code(err), "%v", err)
		assert.ErrorContains(t, err, "too busy")
		assert.Equal(t, 25*time.Second, time.Since(began))
		_, err = run("x.echo", nil)
		assert.NoError(t, err)

		// Too many wait already: one runs, and 32 wait.
		var waiting []<-chan error
		for range 33 {
			waiting = append(waiting, slow(1))
		}
		_, err = run("x.echo", nil)
		assert.Equal(t, service.CodeUnavailable, code(err))
		for _, w := range waiting {
			<-w
		}

		// While its plugin is reloaded, an action isn't unknown.
		first = slow(10)
		go func() { _, _ = f.Service.Reload(ctx, "x") }()
		synctest.Wait()
		_, err = run("x.echo", nil)
		assert.Equal(t, service.CodeUnavailable, code(err))
		assert.NoError(t, <-first, "the reload waits for it")
		synctest.Wait()
		_, err = run("x.echo", nil)
		assert.NoError(t, err)

		first = slow(10)
		p, err := f.Service.Disable(ctx, "x")
		require.NoError(t, err)
		assert.Equal(t, api.PluginDisabled, p.State)
		err = <-first
		assert.Equal(t, service.CodeUnavailable, code(err))
		assert.ErrorContains(t, err, "stopped or reloaded")
		_, err = run("x.echo", nil)
		assert.Equal(t, service.CodeNotFound, code(err))
	})
}
