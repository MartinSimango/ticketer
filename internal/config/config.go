// Package config loads the daemon's configuration from the environment.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
)

// DefaultPort is deliberately not the TypeScript app's 5164, so both can run.
const DefaultPort = 7331

// Config is the full application configuration.
type Config struct {
	// Port is the loopback port the daemon listens on (TICKETER_PORT).
	Port int
	// DataDir holds everything the daemon stores (TICKETER_DATA_DIR). Always
	// absolute.
	DataDir string
	// LogLevel is debug, info, warn or error (TICKETER_LOG_LEVEL).
	LogLevel slog.Level
}

// DatabasePath is the daemon's database. It isn't the TypeScript app's
// tickets.db, which only the importer reads.
func (c Config) DatabasePath() string { return filepath.Join(c.DataDir, "ticketer.db") }

// Load reads the configuration from the environment and checks it.
func Load() (*Config, error) {
	cfg := Config{Port: DefaultPort, DataDir: os.Getenv("TICKETER_DATA_DIR")}

	if raw := os.Getenv("TICKETER_PORT"); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1024 || port > 65535 {
			return nil, fmt.Errorf("TICKETER_PORT must be a number between 1024 and 65535, got %q", raw)
		}
		cfg.Port = port
	}

	if raw := os.Getenv("TICKETER_LOG_LEVEL"); raw != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(raw)); err != nil {
			return nil, fmt.Errorf("TICKETER_LOG_LEVEL must be debug, info, warn or error, got %q", raw)
		}
	}

	if cfg.DataDir == "" {
		dir, err := defaultDataDir()
		if err != nil {
			return nil, err
		}
		cfg.DataDir = dir
	}
	dir, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("resolving TICKETER_DATA_DIR: %w", err)
	}
	cfg.DataDir = dir
	return &cfg, nil
}

// defaultDataDir is ~/Library/Application Support/Ticketer on macOS, and
// $XDG_DATA_HOME/Ticketer or ~/.local/share/Ticketer elsewhere.
func defaultDataDir() (string, error) {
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
