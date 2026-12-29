//go:build unit

package luaapi_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// act runs an action on WEB-001, and returns its result as JSON.
func (f *fixture) act(ctx context.Context, name string, config map[string]any) (string, error) {
	f.Helper()
	action, err := f.actions.Find(name)
	if err != nil {
		return "", err
	}
	ticket, err := f.tickets.Get(f.Context(), "WEB-001")
	require.NoError(f, err)
	out, err := action.Run(ctx, *ticket, config)
	return string(out), err
}

// owners says which plugin has which action, as "action=plugin".
func (f *fixture) owners() []string {
	out := []string{}
	for _, a := range f.actions.List() {
		out = append(out, a.Name+"="+a.Plugin)
	}
	return out
}

// register is a script with actions that return its version.
func register(version string, names ...string) string {
	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, "ticketer.action.register(%q, function() return %q end)\n", name, version)
	}
	return b.String()
}

func TestAction(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", editor, `ticketer.action.register("test.rename", function(ticket, config)
			assert(ticketer.ticket.update(ticket.id, { title = ticket.title .. (config.add or "!") }))
			return { old = ticket.title, labels = ticket.labels }
		end)`)
		assert.Equal(t, []string{"test.rename=a"}, f.owners())

		out, err := f.act(t.Context(), "test.rename", map[string]any{"add": "?"})
		require.NoError(t, err)
		assert.JSONEq(t, `{"old": "First", "labels": {}}`, out)
		_, err = f.act(events.WithOrigin(t.Context(), "automation:x", 2), "test.rename", nil)
		require.NoError(t, err)
		_, err = f.act(events.WithOrigin(t.Context(), "automation:x", events.MaxDepth), "test.rename", nil)
		var failed *scripting.ActionError
		require.ErrorAs(t, err, &failed, "the loop protection holds for actions")

		ticket, err := f.tickets.Get(t.Context(), "WEB-001")
		require.NoError(t, err)
		assert.Equal(t, "First?!", ticket.Title)
		changes := f.events("2")
		require.Len(t, changes, 2)
		assert.Equal(t, "plugin:a", changes[0].Origin)
		assert.Equal(t, 1, changes[0].Depth, "a reaction to a person or agent")
		assert.Equal(t, 3, changes[1].Depth)

		_, err = f.act(t.Context(), "test.nope", nil)
		assert.ErrorIs(t, err, scripting.ErrNoAction)
	})
}

func TestAction_Mistakes(t *testing.T) {
	many := `for i = 1, 51 do ticketer.action.register("a.n" .. i, print) end`
	bubble(t, func(t *testing.T, f *fixture) {
		for i, tt := range []struct {
			permissions []string
			src, want   string
		}{
			{without("tickets:read"), `ticketer.action.register("a.b", print)`, `has no permission "tickets:read"`},
			{reader, `ticketer.action.register()`, "argument 1 of ticketer.action.register must be a text"},
			{reader, `ticketer.action.register("a.b")`, "argument 2 of ticketer.action.register must be a function"},
			{reader, `ticketer.action.register("A.b", print)`, "lower case letters"},
			{reader, `ticketer.action.register("a..b", print)`, "lower case letters"},
			{reader, `ticketer.action.register("a/b", print)`, "lower case letters"},
			{reader, `ticketer.action.register("", print)`, "lower case letters"},
			{reader, `ticketer.action.register(("a"):rep(65), print)`, "up to 64"},
			{reader, `ticketer.action.register("ticket.move", print)`, "are Ticketer's own"},
			{reader, `ticketer.action.register("webhook.post", print)`, "are Ticketer's own"},
			{reader, register("1", "a.b", "a.b"), `two actions with the name "a.b"`},
			{reader, many, "at most 50 actions"},
		} {
			s := f.run(fmt.Sprintf("p%d", i), tt.permissions, tt.src)
			assert.Equal(t, scripting.StateFailed, s.State, tt.src)
			assert.Contains(t, s.Error, tt.want, tt.src)
		}
		assert.Empty(t, f.owners(), "nothing of a plugin that didn't load is left")

		f.running("late", reader, `ticketer.action.register("late.one", function()
			ticketer.action.register("late.two", print)
		end)`)
		_, err := f.act(t.Context(), "late.one", nil)
		assert.ErrorContains(t, err, "only be used while the plugin is loaded")
		assert.Equal(t, []string{"late.one=late"}, f.owners())
	})
}

func TestAction_Results(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", reader, `
			local function action(name, fn) ticketer.action.register("r." .. name, fn) end
			action("nothing", function() end)
			action("number", function() return 1.5, "more" end)
			action("bytes", function() return "\255" end)
			action("gives_up", function() return nil, "no such branch" end)
			action("throws", function() error("oh no") end)
			action("fn", function() return print end)
			action("inside", function() return { print } end)
			action("infinite", function() return { x = 1 / 0 } end)
			action("large", function() return ("x"):rep(64 * 1024) end)`)
		for name, want := range map[string]string{"nothing": "null", "number": "1.5", "bytes": "\"\ufffd\""} {
			out, err := f.act(t.Context(), "r."+name, nil)
			require.NoError(t, err, name)
			assert.Equal(t, want, out, name)
		}
		// These are not the plugin's fault, so it goes on.
		for range 6 {
			for name, want := range map[string]string{
				"gives_up": "no such branch", "fn": "it ran, but it returned a function",
				"infinite": "it ran, but its result has a number", "large": "it ran, but its result is larger than 64 KiB",
			} {
				_, err := f.act(t.Context(), "r."+name, nil)
				var failed *scripting.ActionError
				require.ErrorAs(t, err, &failed, name)
				assert.Contains(t, failed.Message, want)
			}
		}
		assert.Empty(t, f.status("a").Error)

		_, err := f.act(t.Context(), "r.inside", nil)
		assert.ErrorContains(t, err, "a function can't be used here")
		for range 4 {
			_, err := f.act(t.Context(), "r.throws", nil)
			assert.ErrorContains(t, err, "oh no")
		}
		synctest.Wait()
		assert.Equal(t, scripting.StateFailed, f.status("a").State, "stopped after 5 failures in a row")
		assert.Empty(t, f.owners(), "and its actions are gone")
	})
}

func TestAction_TakesTooLong(t *testing.T) {
	out := logs(t)
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", editor, `
			ticketer.action.register("slow.sleep", function(ticket) ticketer.sleep(3600) end)
			ticketer.action.register("slow.title", function(ticket) return ticket.title end)`)
		_, err := f.tickets.Update(t.Context(), "WEB-001", api.TicketUpdate{Title: new("very secret")})
		require.NoError(t, err)
		began := time.Now()
		_, err = f.act(t.Context(), "slow.sleep", nil)
		var failed *scripting.ActionError
		require.ErrorAs(t, err, &failed)
		assert.Contains(t, failed.Message, "stopped after 1m0s")
		assert.Equal(t, time.Minute, time.Since(began))
		title, err := f.act(t.Context(), "slow.title", nil)
		require.NoError(t, err, "the plugin and everything else go on")
		assert.Equal(t, `"very secret"`, title)

		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		_, err = f.act(ctx, "slow.sleep", nil)
		assert.ErrorIs(t, err, context.Canceled)
	})
	assert.NotContains(t, out.String(), "very secret", "results and tickets aren't logged")
}

func TestAction_BelongsToOnePlugin(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("b", reader, register("b1", "x.one", "x.two"))
		time.Sleep(time.Second)
		s := f.run("a", reader, register("a1", "x.zero", "x.one"))
		assert.Equal(t, scripting.StateFailed, s.State)
		assert.Contains(t, s.Error, `plugins/a.lua: the plugin "b" already has an action with the name "x.one"`)
		assert.Equal(t, []string{"x.one=b", "x.two=b"}, f.owners())

		// The one that was enabled first has it after a restart too, although a
		// is before b.
		f.halt()
		assert.Empty(t, f.owners())
		f.start(safehttp.Options{})
		synctest.Wait()
		assert.Equal(t, []string{"x.one=b", "x.two=b"}, f.owners())

		// A new version that wants a name of another plugin doesn't take over.
		f.running("a", reader, register("a2", "x.zero"))
		s = f.run("a", reader, register("a3", "x.two", "x.three"))
		assert.Equal(t, scripting.StateRunning, s.State)
		assert.Contains(t, s.Error, `"x.two"`)
		assert.Equal(t, []string{"x.one=b", "x.two=b", "x.zero=a"}, f.owners())
		out, err := f.act(t.Context(), "x.zero", nil)
		require.NoError(t, err)
		assert.Equal(t, `"a2"`, out)

		// Moving one to another plugin takes one reload, whichever comes first.
		reload := func(a, b []string) {
			f.write("plugins/a.lua", declare(reader)+register("a", a...))
			f.write("plugins/b.lua", declare(reader)+register("b", b...))
			require.NoError(t, f.manager.Reload(t.Context()))
		}
		reload([]string{"x.one"}, []string{"x.two"})
		assert.Equal(t, []string{"x.one=a", "x.two=b"}, f.owners())
		reload([]string{"x.zero"}, []string{"x.one", "x.two"})
		assert.Equal(t, []string{"x.one=b", "x.two=b", "x.zero=a"}, f.owners())
		assert.Empty(t, f.status("a").Error+f.status("b").Error)

		// Two that want to swap wait for each other, and stay as they are.
		reload([]string{"x.one", "x.two"}, []string{"x.zero"})
		assert.Equal(t, []string{"x.one=b", "x.two=b", "x.zero=a"}, f.owners())
		assert.Contains(t, f.status("a").Error, "already has an action")
		assert.Contains(t, f.status("b").Error, "already has an action")

		reload([]string{"x.one", "x.two"}, nil)
		assert.Equal(t, []string{"x.one=a", "x.two=a"}, f.owners())

		// Also from a plugin whose file is gone.
		require.NoError(t, os.Remove(filepath.Join(f.dir, "plugins/a.lua")))
		f.write("plugins/b.lua", declare(reader)+register("b6", "x.two"))
		require.NoError(t, f.manager.Reload(t.Context()))
		assert.Equal(t, []string{"x.two=b"}, f.owners())
	})
}

func TestAction_DuringReloads(t *testing.T) {
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", reader, register("1", "x.one", "x.two"))
		old, err := f.actions.Find("x.one")
		require.NoError(t, err)

		// A version that doesn't load leaves the actions as they were.
		s := f.run("a", reader, register("2", "x.one", "x.three")+`error("late")`)
		assert.Contains(t, s.Error, "late")
		assert.Equal(t, []string{"x.one=a", "x.two=a"}, f.owners())
		out, err := f.act(t.Context(), "x.one", nil)
		require.NoError(t, err)
		assert.Equal(t, `"1"`, out)

		f.running("a", reader, register("3", "x.one"))
		assert.Equal(t, []string{"x.one=a"}, f.owners())
		out, err = f.act(t.Context(), "x.one", nil)
		require.NoError(t, err)
		assert.Equal(t, `"3"`, out)
		_, err = old.Run(t.Context(), api.Ticket{}, nil)
		assert.ErrorIs(t, err, scripting.ErrStopped, "the old version is over")

		require.NoError(t, f.manager.Disable(t.Context(), "a"))
		assert.Empty(t, f.owners())
	})
}
