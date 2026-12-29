//go:build unit

package service_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// Nothing is ever granted that the user wasn't shown.
func TestPlugins_EnableIsExact(t *testing.T) {
	f := testsupport.NewPlugins(t, testsupport.NewStore(t), 20*time.Second)
	enable := func(permissions ...string) error {
		_, err := f.Service.Enable(t.Context(), "a", api.PluginEnable{Permissions: append([]string{}, permissions...)})
		return err
	}
	f.Write(t, "a", `ticketer.plugin{ permissions = { "tickets:read" } }`)
	for _, permissions := range [][]string{{}, {"tickets:write"}, {"tickets:read", "tickets:write"}} {
		err := enable(permissions...)
		assert.Equal(t, service.CodeConflict, code(err), permissions)
		assert.ErrorContains(t, err, "It asks for tickets:read")
	}
	assert.Equal(t, service.CodeValidationFailed, code(enable("everything")))

	// It changes between the question and the answer.
	f.Write(t, "a", `ticketer.plugin{ permissions = { "tickets:read", "network:evil.example.com" } }`)
	err := enable("tickets:read")
	assert.Equal(t, service.CodeConflict, code(err))
	assert.ErrorContains(t, err, "network:evil.example.com")

	// Also one that asks for nothing isn't enabled by saying nothing.
	f.Write(t, "a", `print("hi")`)
	_, err = f.Service.Enable(t.Context(), "a", api.PluginEnable{})
	assert.Equal(t, service.CodeValidationFailed, code(err))

	f.Write(t, "a", `x = = 1`)
	assert.Equal(t, service.CodeConflict, code(enable()), "a mistake in the file")
	_, err = f.Service.Enable(t.Context(), "nope", api.PluginEnable{Permissions: []string{}})
	assert.Equal(t, service.CodeNotFound, code(err))

	p, err := f.Service.Get("a")
	require.NoError(t, err)
	assert.Equal(t, api.PluginFailed, p.State)
	assert.Nil(t, p.ErrorAt)
	assert.Equal(t, []string{}, p.Granted)
	assert.NoFileExists(t, filepath.Join(f.Dir, "plugins.json"))
}

func TestPlugins_RunScript(t *testing.T) {
	f := testsupport.NewPlugins(t, testsupport.NewStore(t), 20*time.Second)
	out, err := f.Service.Run(t.Context(), api.ScriptRun{Source: `print("a"); ticketer.log.warn("b"); ticketer.log.error("c")`})
	require.NoError(t, err)
	assert.Equal(t, api.ScriptResult{Log: []api.ScriptMessage{{Level: api.LogInfo, Message: "a"}, {Level: api.LogWarn, Message: "b"}, {Level: api.LogError, Message: "c"}}}, *out)

	out, err = f.Service.Run(t.Context(), api.ScriptRun{Source: "\nerror('x')", Name: new("my script.lua")})
	require.NoError(t, err)
	assert.Equal(t, api.ScriptResult{Log: []api.ScriptMessage{}, Error: new("my script.lua:2: x")}, *out)

	_, err = f.Service.Run(t.Context(), api.ScriptRun{Source: strings.Repeat(" ", 256<<10+1), Name: new("a\nb"), Permissions: &[]string{"files:read"}})
	var invalid *service.Error
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, service.CodeValidationFailed, invalid.Code)
	assert.Len(t, invalid.Fields, 3)

	f.Manager.Stop()
	_, err = f.Service.Run(t.Context(), api.ScriptRun{Source: ""})
	assert.Equal(t, service.CodeUnavailable, code(err))
}
