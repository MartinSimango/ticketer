//go:build unit

package service_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// settings returns the service of a daemon running with the defaults and env.
func settings(t *testing.T, env config.Settings) (*service.SettingsService, config.Config) {
	t.Helper()
	cfg, err := config.Config{DataDir: t.TempDir(), Env: env}.Reload()
	require.NoError(t, err)
	return service.NewSettingsService(cfg), cfg
}

func requireInvalid(t *testing.T, err error, field, message string) {
	t.Helper()
	var svcErr *service.Error
	require.ErrorAs(t, err, &svcErr)
	assert.Equal(t, service.CodeValidationFailed, svcErr.Code)
	require.Len(t, svcErr.Fields, 1)
	assert.Equal(t, field, svcErr.Fields[0].Field)
	assert.Contains(t, svcErr.Fields[0].Message, message)
}

func TestSettings_Defaults(t *testing.T) {
	s, cfg := settings(t, config.Settings{})
	got, err := s.Get()
	require.NoError(t, err)
	assert.Equal(t, &api.Settings{
		Port: 7331, DatabasePath: filepath.Join(cfg.DataDir, "ticketer.db"),
		AllowedOrigins: []string{}, FixedByEnv: []string{},
	}, got)
}

func TestSettings_Update(t *testing.T) {
	s, cfg := settings(t, config.Settings{})
	db := filepath.Join(t.TempDir(), "sub", "other.db")

	got, err := s.Update(t.Context(), api.SettingsUpdate{Port: new(8001)})
	require.NoError(t, err)
	assert.Equal(t, 8001, got.Port)
	assert.True(t, got.RestartRequired)

	got, err = s.Update(t.Context(), api.SettingsUpdate{DatabasePath: &db, AllowedOrigins: &[]string{"http://localhost:5173/"}})
	require.NoError(t, err)
	assert.Equal(t, &api.Settings{
		Port: 8001, DatabasePath: db, AllowedOrigins: []string{"http://localhost:5173"},
		FixedByEnv: []string{}, RestartRequired: true,
	}, got)
	again, err := s.Get()
	require.NoError(t, err)
	assert.Equal(t, got, again)

	// Changing everything back leaves nothing to restart for.
	got, err = s.Update(t.Context(), api.SettingsUpdate{
		Port: new(7331), DatabasePath: new(cfg.DatabasePath()), AllowedOrigins: &[]string{},
	})
	require.NoError(t, err)
	assert.False(t, got.RestartRequired)
}

func TestSettings_RefusesInvalidValues(t *testing.T) {
	s, cfg := settings(t, config.Settings{})
	text := filepath.Join(t.TempDir(), "notes.txt")
	require.NoError(t, os.WriteFile(text, []byte("not a database, but long enough to look at"), 0o600))
	for name, tc := range map[string]struct {
		in             api.SettingsUpdate
		field, message string
	}{
		"port":              {api.SettingsUpdate{Port: new(80)}, "port", "between 1024 and 65535"},
		"relative path":     {api.SettingsUpdate{DatabasePath: new("x.db")}, "database_path", "absolute"},
		"old database":      {api.SettingsUpdate{DatabasePath: new(testsupport.Path("/x/tickets.db"))}, "database_path", "old Ticketer app"},
		"not a database":    {api.SettingsUpdate{DatabasePath: &text}, "database_path", "not a database"},
		"unusable location": {api.SettingsUpdate{DatabasePath: new(filepath.Join(text, "x.db"))}, "database_path", testsupport.NoDirectory},
		"origin":            {api.SettingsUpdate{AllowedOrigins: &[]string{"*"}}, "allowed_origins", "http://localhost:5173"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.Update(t.Context(), tc.in)
			requireInvalid(t, err, tc.field, tc.message)
		})
	}
	assert.NoFileExists(t, filepath.Join(cfg.DataDir, "config", "settings.json"), "nothing was saved")
}

func TestSettings_FixedByEnv(t *testing.T) {
	s, cfg := settings(t, config.Settings{Port: new(8123)})
	got, err := s.Get()
	require.NoError(t, err)
	assert.Equal(t, 8123, got.Port)
	assert.Equal(t, []string{"port"}, got.FixedByEnv)
	assert.False(t, got.RestartRequired)

	_, err = s.Update(t.Context(), api.SettingsUpdate{Port: new(8001)})
	requireInvalid(t, err, "port", "TICKETER_PORT")

	// A form that sends every field back must work, without saving the
	// environment's value.
	_, err = s.Update(t.Context(), api.SettingsUpdate{Port: new(8123), AllowedOrigins: &[]string{"http://a.test"}})
	require.NoError(t, err)
	saved, err := cfg.ReadSettings()
	require.NoError(t, err)
	assert.Equal(t, config.Settings{AllowedOrigins: &[]string{"http://a.test"}}, saved)
}

func TestSettings_BrokenFile(t *testing.T) {
	s, cfg := settings(t, config.Settings{})
	path := filepath.Join(cfg.DataDir, "config", "settings.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("{oops"), 0o600))

	_, getErr := s.Get()
	_, updateErr := s.Update(t.Context(), api.SettingsUpdate{Port: new(8001)})
	for _, err := range []error{getErr, updateErr} {
		var svcErr *service.Error
		require.ErrorAs(t, err, &svcErr)
		assert.Equal(t, service.CodeConflict, svcErr.Code)
		assert.Contains(t, svcErr.Message, path)
	}
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "{oops", string(b), "the user's file isn't overwritten")
}

// The running database, by any name, isn't opened a second time: closing that
// copy would drop the locks SQLite holds for this process.
func TestSettings_AcceptsTheRunningDatabase(t *testing.T) {
	s, cfg := settings(t, config.Settings{})
	store, err := storage.Open(t.Context(), cfg.DatabasePath())
	require.NoError(t, err)
	defer store.Close()
	link := filepath.Join(t.TempDir(), "link.db")
	require.NoError(t, os.Symlink(cfg.DatabasePath(), link))
	got, err := s.Update(t.Context(), api.SettingsUpdate{DatabasePath: &link})
	require.NoError(t, err)
	assert.Equal(t, link, got.DatabasePath)
	assert.NoError(t, store.Ping(t.Context()))
}
