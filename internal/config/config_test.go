//go:build unit

package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// isolate unsets the variables Load reads, except for the data directory,
// which it points at a temporary one. It returns that directory.
func isolate(t *testing.T) string {
	t.Helper()
	for _, k := range []string{"TICKETER_PORT", "TICKETER_DATABASE", "TICKETER_ALLOWED_ORIGINS", "TICKETER_LOG_LEVEL", "TICKETER_EVENT_RETENTION_DAYS"} {
		t.Setenv(k, "")
		require.NoError(t, os.Unsetenv(k))
	}
	dir := t.TempDir()
	t.Setenv("TICKETER_DATA_DIR", dir)
	t.Setenv("TICKETER_CONFIG_DIR", filepath.Join(dir, "scripts"))
	return dir
}

// slashes is a path as it can stand in JSON.
func slashes(path string) string { return filepath.ToSlash(testsupport.Path(path)) }

func writeSettings(t *testing.T, dir, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "config"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config", "settings.json"), []byte(content), 0o600))
}

func TestLoad(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		dir := isolate(t)
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, 7331, cfg.Port)
		assert.Equal(t, "INFO", cfg.LogLevel.String())
		assert.Equal(t, 30, cfg.EventRetentionDays)
		assert.Equal(t, filepath.Join(dir, "ticketer.db"), cfg.DatabasePath())
		assert.Empty(t, cfg.AllowedOrigins)
		assert.NoDirExists(t, filepath.Join(dir, "config"), "loading writes nothing")
	})

	t.Run("config directory", func(t *testing.T) {
		isolate(t)
		testsupport.SetHome(t, testsupport.Path("/home/me"))
		for env, want := range map[string]string{"": "/home/me/.ticketer", "/etc/x/../t": "/etc/t"} {
			if env != "" {
				env = testsupport.Path(env)
			}
			t.Setenv("TICKETER_CONFIG_DIR", env)
			cfg, err := config.Load()
			require.NoError(t, err)
			assert.Equal(t, testsupport.Path(want), cfg.ConfigDir)
		}
		t.Setenv("TICKETER_CONFIG_DIR", "some/dir")
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.True(t, filepath.IsAbs(cfg.ConfigDir))
	})

	t.Run("environment, then file, then default", func(t *testing.T) {
		dir := isolate(t)
		writeSettings(t, dir, `{"port":8001,"database_path":"`+slashes("/data/file.db")+`"}`)
		t.Setenv("TICKETER_PORT", "8123")
		t.Setenv("TICKETER_LOG_LEVEL", "debug")
		t.Setenv("TICKETER_EVENT_RETENTION_DAYS", "7")
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, 8123, cfg.Port, "environment")
		assert.Equal(t, testsupport.Path("/data/file.db"), cfg.DatabasePath(), "file")
		assert.Empty(t, cfg.AllowedOrigins, "default")
		assert.Equal(t, "DEBUG", cfg.LogLevel.String())
		assert.Equal(t, 7, cfg.EventRetentionDays)
	})

	t.Run("everything from the environment", func(t *testing.T) {
		dir := isolate(t)
		writeSettings(t, dir, `{"port":8001,"database_path":"`+slashes("/data/file.db")+`","allowed_origins":["http://file"]}`)
		t.Setenv("TICKETER_PORT", "8123")
		t.Setenv("TICKETER_DATABASE", "rel/env.db")
		t.Setenv("TICKETER_ALLOWED_ORIGINS", "http://localhost:5173, tauri://localhost")
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, 8123, cfg.Port)
		assert.True(t, filepath.IsAbs(cfg.DatabasePath()), "a relative path is made absolute")
		assert.Equal(t, "env.db", filepath.Base(cfg.DatabasePath()))
		assert.Equal(t, []string{"http://localhost:5173", "tauri://localhost"}, cfg.AllowedOrigins)
	})

	t.Run("a relative data directory is made absolute", func(t *testing.T) {
		isolate(t)
		t.Setenv("TICKETER_DATA_DIR", "some/dir")
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.True(t, filepath.IsAbs(cfg.DataDir))
	})

	t.Run("the old app's settings and variable are ignored", func(t *testing.T) {
		dir := isolate(t)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"port":9999,"dbPath":"/x"}`), 0o600))
		t.Setenv("TICKETER_DB", "/old/tickets.db")
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, 7331, cfg.Port)
		assert.Equal(t, filepath.Join(dir, "ticketer.db"), cfg.DatabasePath())
	})

	for name, env := range map[string][2]string{
		"port not a number": {"TICKETER_PORT", "abc"},
		"port too low":      {"TICKETER_PORT", "80"},
		"port too high":     {"TICKETER_PORT", "70000"},
		"unknown log level": {"TICKETER_LOG_LEVEL", "loud"},
		"old database":      {"TICKETER_DATABASE", testsupport.Path("/x/tickets.db")},
		"wildcard origin":   {"TICKETER_ALLOWED_ORIGINS", "*"},
		"no retention":      {"TICKETER_EVENT_RETENTION_DAYS", "0"},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			t.Setenv(env[0], env[1])
			_, err := config.Load()
			require.Error(t, err)
			assert.Contains(t, err.Error(), env[0])
		})
	}
}

func TestLoad_InvalidSettingsFile(t *testing.T) {
	for name, tc := range map[string]struct{ content, want string }{
		"not JSON":        {`{"port":`, "not valid JSON"},
		"empty":           {``, "not valid JSON"},
		"trailing text":   {`{} {}`, "not valid JSON"},
		"wrong type":      {`{"port":"8000"}`, "port"},
		"unknown setting": {`{"prot":8000}`, "prot"},
		"invalid port":    {`{"port":80}`, "between 1024 and 65535"},
		"relative path":   {`{"database_path":"x.db"}`, "absolute"},
		"old database":    {`{"database_path":"` + slashes("/x/tickets.db") + `"}`, "old Ticketer app"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := isolate(t)
			writeSettings(t, dir, tc.content)
			_, err := config.Load()
			require.Error(t, err)
			assert.Contains(t, err.Error(), filepath.Join(dir, "config", "settings.json"))
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestSettings_Normalize(t *testing.T) {
	link := filepath.Join(t.TempDir(), "link.db")
	target := filepath.Join(t.TempDir(), "tickets.db")
	require.NoError(t, os.WriteFile(target, nil, 0o600))
	require.NoError(t, os.Symlink(target, link))

	t.Run("database path", func(t *testing.T) {
		for path, want := range map[string]string{
			" /a/b/../c.db ": "/a/c.db",
			"/a/tickets2.db": "/a/tickets2.db",
			"":               "",
			"a.db":           "",
			"~/a.db":         "",
			"/a/tickets.db":  "",
			"/a/Tickets.DB":  "", // the same file on macOS
			"/a/b\x00.db":    "",
			link:             "",
		} {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(path), "/"); ok {
				path = " " + testsupport.Path("/"+rest) + " "
			}
			got, invalid := config.Settings{DatabasePath: &path}.Normalize()
			if want == "" {
				require.Len(t, invalid, 1, "%q", path)
				assert.Equal(t, config.FieldDatabasePath, invalid[0].Field)
				continue
			}
			assert.Empty(t, invalid, "%q", path)
			assert.Equal(t, testsupport.Path(want), *got.DatabasePath)
		}
	})

	t.Run("origins are written as browsers send them", func(t *testing.T) {
		got, invalid := config.Settings{AllowedOrigins: &[]string{
			"HTTP://LocalHost:5173/", "http://localhost:5173", "https://a.test:443", "http://a.test:80", "http://[::1]:3000", "tauri://localhost",
		}}.Normalize()
		require.Empty(t, invalid)
		assert.Equal(t, []string{"http://localhost:5173", "https://a.test", "http://a.test", "http://[::1]:3000", "tauri://localhost"}, *got.AllowedOrigins)
	})

	for _, origin := range []string{
		"", "null", "*", "http://*", "http://*.a.test", "localhost:5173", "http://", "http://a.test/path", "http://a.test?q",
		"http://a.test/?", "http://a.test#x", "http://u@a.test", "file:///x", "http://a.test:", "http://a.test:x", "http://:80", "http://a b", "http://bücher.test",
	} {
		t.Run("refuses origin "+origin, func(t *testing.T) {
			_, invalid := config.Settings{AllowedOrigins: &[]string{origin}}.Normalize()
			require.Len(t, invalid, 1)
			assert.Equal(t, config.FieldAllowedOrigins, invalid[0].Field)
		})
	}
}

func TestConfig_SaveSettings(t *testing.T) {
	dir := isolate(t)
	cfg, err := config.Load()
	require.NoError(t, err)

	for _, port := range []int{8001, 8002} { // creates, then replaces
		require.NoError(t, cfg.SaveSettings(config.Settings{Port: &port}))
		got, err := cfg.ReadSettings()
		require.NoError(t, err)
		assert.Equal(t, config.Settings{Port: &port}, got)
	}
	reloaded, err := cfg.Reload()
	require.NoError(t, err)
	assert.Equal(t, 8002, reloaded.Port)

	entries, err := os.ReadDir(filepath.Join(dir, "config"))
	require.NoError(t, err)
	require.Len(t, entries, 1, "no temporary files are left")
	info, err := entries[0].Info()
	require.NoError(t, err)
	testsupport.AssertPrivate(t, info)
}
