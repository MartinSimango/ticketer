//go:build unit

package luaapi_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/scripting"
)

// script runs a script once, and returns what it logged at each level.
func (f *fixture) script(permissions []string, src string) (map[slog.Level][]string, error) {
	f.Helper()
	messages, dropped, failure, err := f.manager.Run(f.Context(), scripting.Script{File: "test.lua", Source: []byte(src), Permissions: permissions})
	require.NoError(f, err)
	assert.Zero(f, dropped)
	out := map[slog.Level][]string{}
	for _, m := range messages {
		out[m.Level] = append(out[m.Level], m.Text)
	}
	return out, failure
}

func TestScript(t *testing.T) {
	log := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("reacts", editor, `ticketer.on("ticket.updated", function(event)
			if event.data.previous.title then ticketer.ticket.update(event.entity_id, { assignee = event.origin }) end
		end)`)
		out, failure := f.script(editor, `
			local ticket = assert(ticketer.ticket.get("WEB-001"))
			print("title:", ticket.title)
			ticketer.log.warn("careful")
			assert(ticketer.ticket.update(ticket.id, { title = "Second" }))
			ticketer.log.error("done")
			assert(ticketer.ticket.get("WEB-009"))`)
		assert.Equal(t, map[slog.Level][]string{slog.LevelInfo: {"title: First"}, slog.LevelWarn: {"careful"}, slog.LevelError: {"done"}}, out)
		assert.EqualError(t, failure, "test.lua:7: Ticket not found: WEB-009", "with what it logged before")
		synctest.Wait()

		changes := f.events("2")
		require.Len(t, changes, 2)
		assert.Equal(t, "script", changes[0].Origin)
		assert.Equal(t, 1, changes[0].Depth)
		assert.Equal(t, "plugin:reacts", changes[1].Origin)
		assert.Equal(t, 2, changes[1].Depth)
		list, err := f.manager.List()
		require.NoError(t, err)
		assert.Len(t, list, 3, "a script is no plugin; the others are the built-in ones")
	})
	for _, private := range []string{"title:", "First", "careful", "WEB-009", "ticketer.ticket"} {
		assert.NotContains(t, log.String(), private)
	}
}

// A script has only what it was given, and nothing that lasts.
func TestScript_Limits(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.write("config.lua", `return { script = { secret = 1 }, a = { secret = 1 } }`)
		f.write("plugins/helper.lua", `return 1`)
		f.running("a", reader, register("1", "x.one")+`global = 1`)
		for src, want := range map[string]string{
			`ticketer.ticket.list()`:                               `the script has no permission "tickets:read": run it with --allow tickets:read`,
			`ticketer.ticket.create{}`:                             `--allow tickets:write`,
			`ticketer.project.list()`:                              `--allow projects:read`,
			`ticketer.webhook.post("http://example.com:81/x", {})`: `--allow network:example.com:81`,
			`ticketer.on("ticket.created", print)`:                 `ticketer.on can't be used here: a script that is run with "ticketer run" ends at once`,
			`ticketer.timer.every(60, print)`:                      `ticketer.timer.every can't be used here`,
			`ticketer.action.register("a.b", print)`:               `ticketer.action.register can't be used here`,
			`ticketer.plugin{ permissions = { "tickets:read" } }`:  `ticketer.plugin{...} can't be used here`,
			`require("helper")`:                                    "there are no modules here",
			`io.open("/etc/passwd")`:                               "attempt to index a non-table object(nil)",
			`os.execute("ls")`:                                     "attempt to call a non-function object",
			`x = = 1`:                                              "test.lua:1: syntax error",
			"\x1bLua":                                              "compiled Lua can't be loaded",
			`ticketer.sleep(3600)`:                                 "stopped after 1m0s",
		} {
			_, failure := f.script(nil, src)
			require.Error(t, failure, src)
			assert.Contains(t, failure.Error(), want, src)
		}
		out, failure := f.script(nil, `print(next(ticketer.config), global, ticketer.note(1))`)
		require.NoError(t, failure)
		assert.Equal(t, []string{"nil nil"}, out[slog.LevelInfo], "nothing of the plugins, or of their settings")
		assert.Equal(t, []string{"x.one=a"}, f.owners())
		assert.Equal(t, scripting.StateRunning, f.status("a").State)
		assert.Empty(t, f.status("a").Error)
	})
}

func TestScript_AtOnce(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		long := scripting.Script{File: "x.lua", Source: []byte(`print("x"); ticketer.sleep(30); ticketer.note("ended")`)}
		results := make(chan error, 10)
		run := func(ctx context.Context) {
			go func() {
				_, _, failure, err := f.manager.Run(ctx, long)
				results <- errors.Join(failure, err)
			}()
		}
		ctx, cancel := context.WithCancel(t.Context())
		run(ctx)
		for range 3 {
			run(t.Context())
		}
		synctest.Wait()
		_, _, _, err := f.manager.Run(t.Context(), long)
		assert.ErrorIs(t, err, scripting.ErrTooManyScripts)
		cancel()
		assert.ErrorIs(t, <-results, context.Canceled)
		time.Sleep(31 * time.Second)
		for range 3 {
			assert.NoError(t, <-results)
		}
		assert.Equal(t, []any{"ended", "ended", "ended"}, f.taken())

		// The daemon doesn't wait for one.
		run(t.Context())
		synctest.Wait()
		began := time.Now()
		f.halt()
		assert.Less(t, time.Since(began), time.Second)
		assert.ErrorIs(t, <-results, scripting.ErrStopping)
		_, _, _, err = f.manager.Run(t.Context(), long)
		assert.ErrorIs(t, err, scripting.ErrStopping)
		f.start(safehttp.Options{}) // for the end of the test
	})
}

func TestScript_GetsTheServicesErrors(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		out, failure := f.script(editor, `print(ticketer.ticket.create{ project = "WEB", title = "" })`)
		require.NoError(t, failure)
		assert.Equal(t, []string{"nil title is required"}, out[slog.LevelInfo])
	})
}
