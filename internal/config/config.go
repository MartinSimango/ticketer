// Package config loads the daemon's configuration: from the environment, then
// the settings file, then the defaults.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// DefaultPort isn't the old app's 5164, so that both can run during a move.
const DefaultPort = 7331

// DefaultEventRetentionDays is how long events are kept.
const DefaultEventRetentionDays = 30

// Config is the full application configuration.
type Config struct {
	// Port is the loopback port the daemon listens on (TICKETER_PORT).
	Port int
	// DataDir holds everything the daemon stores (TICKETER_DATA_DIR). Always
	// absolute.
	DataDir string
	// ConfigDir holds the files the user writes: config.lua, plugins and
	// automations
	// (TICKETER_CONFIG_DIR). Always absolute; it need not exist.
	ConfigDir string
	// Database is the database's path (TICKETER_DATABASE), or "" for the
	// default. Read it with DatabasePath.
	Database string
	// AllowedOrigins are the web origins, besides the daemon's own, that may
	// use the API (TICKETER_ALLOWED_ORIGINS, separated by commas).
	AllowedOrigins []string
	// LogLevel is debug, info, warn or error (TICKETER_LOG_LEVEL).
	LogLevel slog.Level
	// EventRetentionDays is how long events are kept
	// (TICKETER_EVENT_RETENTION_DAYS).
	EventRetentionDays int
	// Env holds the settings the environment fixes.
	Env Settings
}

// DatabasePath is the daemon's database. It is never the old app's tickets.db,
// which only the importer reads.
func (c Config) DatabasePath() string {
	if c.Database != "" {
		return c.Database
	}
	return filepath.Join(c.DataDir, "ticketer.db")
}

// LogPath is the daemon's log file.
func (c Config) LogPath() string { return filepath.Join(c.DataDir, "logs", "ticketer.log") }

// PluginsPath is the file that says which plugins the user allowed, and what.
func (c Config) PluginsPath() string { return filepath.Join(c.DataDir, "config", "plugins.json") }

// AutomationsPath is the same for the files with automation rules.
func (c Config) AutomationsPath() string {
	return filepath.Join(c.DataDir, "config", "automations.json")
}

// URL is the daemon's address.
func (c Config) URL() string { return "http://127.0.0.1:" + strconv.Itoa(c.Port) }

// Load reads the configuration and checks it.
func Load() (*Config, error) {
	dir, err := DataDir()
	if err != nil {
		return nil, err
	}
	configDir, err := configDir()
	if err != nil {
		return nil, err
	}
	cfg := Config{DataDir: dir, ConfigDir: configDir, EventRetentionDays: DefaultEventRetentionDays}

	if raw := os.Getenv("TICKETER_LOG_LEVEL"); raw != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(raw)); err != nil {
			return nil, fmt.Errorf("TICKETER_LOG_LEVEL must be debug, info, warn or error, got %q", raw)
		}
	}

	if raw := os.Getenv("TICKETER_EVENT_RETENTION_DAYS"); raw != "" {
		days, err := strconv.Atoi(raw)
		if err != nil || days < 1 || days > 36500 {
			return nil, fmt.Errorf("TICKETER_EVENT_RETENTION_DAYS must be a number between 1 and 36500, got %q", raw)
		}
		cfg.EventRetentionDays = days
	}

	if cfg.Env, err = envSettings(); err != nil {
		return nil, err
	}
	cfg, err = cfg.Reload()
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

// DataDir is the data directory Load uses. It needs no valid settings.
func DataDir() (string, error) {
	raw := os.Getenv("TICKETER_DATA_DIR")
	if raw == "" {
		return DefaultDataDir()
	}
	dir, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("resolving TICKETER_DATA_DIR: %w", err)
	}
	return dir, nil
}

// configDir is ~/.config/ticketer, on macOS too.
func configDir() (string, error) {
	dir := os.Getenv("TICKETER_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("finding the home directory (set TICKETER_CONFIG_DIR instead): %w", err)
		}
		dir = filepath.Join(home, ".config", "ticketer")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolving TICKETER_CONFIG_DIR: %w", err)
	}
	return dir, nil
}

// Reload returns the configuration as a daemon started now would have it: the
// settings file is read again, and the rest stays.
func (c Config) Reload() (Config, error) {
	file, err := c.ReadSettings()
	if err != nil {
		return Config{}, err
	}
	c.Port, c.Database, c.AllowedOrigins = DefaultPort, "", nil
	for _, s := range []Settings{file, c.Env} { // the last one wins
		if s.Port != nil {
			c.Port = *s.Port
		}
		if s.DatabasePath != nil {
			c.Database = *s.DatabasePath
		}
		if s.AllowedOrigins != nil {
			c.AllowedOrigins = *s.AllowedOrigins
		}
	}
	return c, nil
}

// EnvVar is the environment variable that sets a settings field.
func EnvVar(field string) string {
	return map[string]string{
		FieldPort:           "TICKETER_PORT",
		FieldDatabasePath:   "TICKETER_DATABASE",
		FieldAllowedOrigins: "TICKETER_ALLOWED_ORIGINS",
	}[field]
}

// envSettings reads the settings that the environment fixes.
func envSettings() (Settings, error) {
	var s Settings
	if raw := os.Getenv(EnvVar(FieldPort)); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil {
			return s, fmt.Errorf("%s must be a number between %d and %d, got %q", EnvVar(FieldPort), minPort, maxPort, raw)
		}
		s.Port = &port
	}
	if raw := os.Getenv(EnvVar(FieldDatabasePath)); raw != "" {
		path, err := filepath.Abs(raw)
		if err != nil {
			return s, fmt.Errorf("resolving %s: %w", EnvVar(FieldDatabasePath), err)
		}
		s.DatabasePath = &path
	}
	if raw := os.Getenv(EnvVar(FieldAllowedOrigins)); raw != "" {
		origins := strings.Split(raw, ",")
		s.AllowedOrigins = &origins
	}
	s, invalid := s.Normalize()
	if len(invalid) > 0 {
		return s, fmt.Errorf("%s: %s", EnvVar(invalid[0].Field), invalid[0].Message)
	}
	return s, nil
}

// DefaultDataDir is ~/Library/Application Support/Ticketer on macOS, and
// $XDG_DATA_HOME/Ticketer or ~/.local/share/Ticketer elsewhere.
func DefaultDataDir() (string, error) {
	if runtime.GOOS != "darwin" {
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			return filepath.Join(xdg, "Ticketer"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory (set TICKETER_DATA_DIR instead): %w", err)
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "Ticketer"), nil
	}
	return filepath.Join(home, ".local", "share", "Ticketer"), nil
}
