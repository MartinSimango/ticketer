//go:build unit

package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
)

// clearEnv unsets the variables Load reads, restoring them after the test.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"TICKETER_PORT", "TICKETER_DATA_DIR", "TICKETER_LOG_LEVEL"} {
		t.Setenv(k, "")
		require.NoError(t, os.Unsetenv(k))
	}
}

func TestLoad(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		clearEnv(t)
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, 7331, cfg.Port)
		assert.Equal(t, "INFO", cfg.LogLevel.String())
		assert.True(t, filepath.IsAbs(cfg.DataDir))
		assert.Equal(t, "Ticketer", filepath.Base(cfg.DataDir))
	})

	t.Run("environment overrides", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TICKETER_PORT", "8123")
		t.Setenv("TICKETER_DATA_DIR", "some/dir")
		t.Setenv("TICKETER_LOG_LEVEL", "debug")
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, 8123, cfg.Port)
		assert.Equal(t, "DEBUG", cfg.LogLevel.String())
		assert.True(t, filepath.IsAbs(cfg.DataDir), "a relative directory is made absolute")
	})

	for name, env := range map[string][2]string{
		"port not a number": {"TICKETER_PORT", "abc"},
		"port too low":      {"TICKETER_PORT", "80"},
		"port too high":     {"TICKETER_PORT", "70000"},
		"unknown log level": {"TICKETER_LOG_LEVEL", "loud"},
	} {
		t.Run(name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(env[0], env[1])
			_, err := config.Load()
			require.Error(t, err)
			assert.Contains(t, err.Error(), env[0])
		})
	}
}
