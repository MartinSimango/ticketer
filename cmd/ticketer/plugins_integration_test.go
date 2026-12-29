//go:build integration

package main_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serveWithPlugins runs the daemon until use returns, and checks that it stops
// quickly. It returns the log.
func serveWithPlugins(t *testing.T, configDir, dataDir string, use func(base string)) string {
	t.Helper()
	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	cmd, out := command(t, port, "serve")
	cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+dataDir, "TICKETER_CONFIG_DIR="+configDir)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	require.Eventually(t, func() bool {
		res, err := http.Get(base + "/health")
		if err == nil {
			res.Body.Close()
		}
		return err == nil
	}, 10*time.Second, 20*time.Millisecond)
	use(base)
	began := time.Now()
	require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
	require.NoError(t, cmd.Wait(), "output:\n%s", out)
	assert.Less(t, time.Since(began), 3*time.Second, "stopping doesn't wait for plugins")
	log, err := os.ReadFile(filepath.Join(dataDir, "logs", "ticketer.log"))
	require.NoError(t, err)
	return string(log)
}

func TestServe_Plugins(t *testing.T) {
	configDir, dataDir := t.TempDir(), t.TempDir()
	write := func(name, content string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0o700))
		require.NoError(t, os.WriteFile(name, []byte(content), 0o600))
	}
	write(filepath.Join(configDir, "config.lua"), `return { good = { greeting = "hello from good" } }`)
	write(filepath.Join(configDir, "plugins/good.lua"), `ticketer.log.info(ticketer.config.greeting)`)
	write(filepath.Join(configDir, "plugins/loop.lua"), `ticketer.log.info("looping"); while true do pcall(function() while true do end end) end`)
	write(filepath.Join(configDir, "plugins/new.lua"), `ticketer.log.info("never enabled")`)
	write(filepath.Join(dataDir, "config/plugins.json"), `{"plugins": {
		"good": {"enabled": true, "file": "plugins/good.lua"},
		"loop": {"enabled": true, "file": "plugins/loop.lua"}
	}}`)
	log := serveWithPlugins(t, configDir, dataDir, func(base string) {
		require.Eventually(t, func() bool {
			b, _ := os.ReadFile(filepath.Join(dataDir, "logs", "ticketer.log"))
			return strings.Contains(string(b), "looping") && strings.Contains(string(b), "hello from good")
		}, 5*time.Second, 20*time.Millisecond)
		status, _ := get(t, base+"/api/v1/projects")
		assert.Equal(t, http.StatusOK, status, "a plugin in a loop holds up nothing")
	})
	assert.Contains(t, log, `"plugin":"good"`)
	assert.NotContains(t, log, "never enabled")
}

func TestServe_NoPlugins(t *testing.T) {
	configDir, dataDir := filepath.Join(t.TempDir(), "missing"), t.TempDir()
	log := serveWithPlugins(t, configDir, dataDir, func(string) {})
	assert.NoDirExists(t, configDir)
	assert.NoFileExists(t, filepath.Join(dataDir, "config", "plugins.json"))
	assert.NotContains(t, log, `"level":"ERROR"`)
}
