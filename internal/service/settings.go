package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// SettingsService reads and changes the settings file. The running daemon
// keeps the configuration it started with.
type SettingsService struct {
	running config.Config
	mu      sync.Mutex // held while the file is read, changed and replaced
}

// NewSettingsService builds a SettingsService for a daemon running with cfg.
func NewSettingsService(cfg config.Config) *SettingsService {
	return &SettingsService{running: cfg}
}

// Get returns the settings the next start will use.
func (s *SettingsService) Get() (*api.Settings, error) {
	next, err := s.running.Reload()
	if err != nil {
		return nil, settingsError(err)
	}
	out := api.Settings{
		Port:           next.Port,
		DatabasePath:   next.DatabasePath(),
		AllowedOrigins: append([]string{}, next.AllowedOrigins...),
		FixedByEnv:     []string{},
		RestartRequired: next.Port != s.running.Port ||
			next.DatabasePath() != s.running.DatabasePath() ||
			!slices.Equal(next.AllowedOrigins, s.running.AllowedOrigins),
	}
	for _, field := range []string{config.FieldPort, config.FieldDatabasePath, config.FieldAllowedOrigins} {
		if next.Env.Has(field) {
			out.FixedByEnv = append(out.FixedByEnv, field)
		}
	}
	return &out, nil
}

// Update saves the fields that are set.
func (s *SettingsService) Update(ctx context.Context, in api.SettingsUpdate) (*api.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.running.ReadSettings()
	if err != nil {
		return nil, settingsError(err)
	}
	change, problems := config.Settings{
		Port: in.Port, DatabasePath: in.DatabasePath, AllowedOrigins: in.AllowedOrigins,
	}.Normalize()
	var invalid []FieldError
	for _, p := range problems {
		invalid = append(invalid, FieldError(p))
	}
	if len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}

	// The environment wins over the file, so saving another value would do
	// nothing. The same value is fine: forms send every field.
	env := s.running.Env
	fixed := func(field string, same bool) {
		if !same {
			invalid = append(invalid, FieldError{field,
				fmt.Sprintf("%s is set by the environment variable %s, so it can't be changed here", field, config.EnvVar(field))})
		}
	}
	if change.Port != nil {
		if env.Port != nil {
			fixed(config.FieldPort, *change.Port == *env.Port)
		} else {
			file.Port = change.Port
		}
	}
	if change.DatabasePath != nil {
		if env.DatabasePath != nil {
			fixed(config.FieldDatabasePath, *change.DatabasePath == *env.DatabasePath)
		} else {
			file.DatabasePath = change.DatabasePath
		}
	}
	if change.AllowedOrigins != nil {
		if env.AllowedOrigins != nil {
			fixed(config.FieldAllowedOrigins, slices.Equal(*change.AllowedOrigins, *env.AllowedOrigins))
		} else {
			file.AllowedOrigins = change.AllowedOrigins
		}
	}
	if len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}

	if change.DatabasePath != nil && env.DatabasePath == nil {
		if err := s.tryDatabase(ctx, *change.DatabasePath); err != nil {
			return nil, NewValidationError(FieldError{config.FieldDatabasePath, "this database can't be used: " + err.Error()})
		}
	}
	if err := s.running.SaveSettings(file); err != nil {
		return nil, err
	}
	return s.Get()
}

// tryDatabase opens the database the way the next start will. If that start
// failed, there would be no daemon left to correct the setting with.
func (s *SettingsService) tryDatabase(ctx context.Context, path string) error {
	if path == s.running.DatabasePath() {
		return nil
	}
	// Nor open the running one by another name: closing a file drops all the
	// locks this process has on it, and SQLite relies on them.
	if a, err := os.Stat(path); err == nil {
		if b, err := os.Stat(s.running.DatabasePath()); err == nil && os.SameFile(a, b) {
			return nil
		}
	}
	store, err := storage.Open(ctx, path)
	if err != nil {
		return err
	}
	return store.Close()
}

// settingsError shows the user what is wrong with a settings file they edited.
func settingsError(err error) error {
	var fileErr *config.SettingsFileError
	if errors.As(err, &fileErr) {
		return NewError(CodeConflict, fileErr.Error(), err)
	}
	return err
}
