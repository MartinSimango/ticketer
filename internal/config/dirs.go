package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// Ticketer 0.1 had its data in OldDataDir and the user's scripts in
// ~/.config/ticketer. Now both are in ~/.ticketer. The data is moved when a
// daemon starts, see MoveData. The scripts stay where the user put them: they
// may belong to a repository with dotfiles.

const databaseFile = "ticketer.db"

// DataDir is the data directory Load uses. It needs no valid settings.
func DataDir() (string, error) { return ResolveDataDir(os.Getenv("TICKETER_DATA_DIR")) }

// ResolveDataDir is the data directory for a value of TICKETER_DATA_DIR, which
// can be empty. It is always absolute.
func ResolveDataDir(raw string) (string, error) {
	if raw == "" {
		return defaultDataDir()
	}
	dir, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("resolving TICKETER_DATA_DIR: %w", err)
	}
	// A "ticketer mcp" or LaunchAgent from before the move still names the old
	// directory. A daemon there would show an empty board.
	if old, err := OldDataDir(); err == nil && dir == old && !exists(old, databaseFile) {
		if moved, err := homeDir(); err == nil && exists(moved, databaseFile) {
			return moved, nil
		}
	}
	return dir, nil
}

// defaultDataDir is ~/.ticketer, or OldDataDir while the data is still there.
// So commands find a daemon of 0.1 until it has stopped.
func defaultDataDir() (string, error) {
	dir, err := homeDir()
	if err != nil {
		return "", fmt.Errorf("%w (set TICKETER_DATA_DIR instead)", err)
	}
	old, err := OldDataDir()
	if err != nil {
		return "", err
	}
	if unmoved(old, dir) {
		return old, nil
	}
	return dir, nil
}

// configDir is ~/.ticketer, or ~/.config/ticketer if only that has scripts.
func configDir() (string, error) {
	if raw := os.Getenv("TICKETER_CONFIG_DIR"); raw != "" {
		dir, err := filepath.Abs(raw)
		if err != nil {
			return "", fmt.Errorf("resolving TICKETER_CONFIG_DIR: %w", err)
		}
		return dir, nil
	}
	dir, err := homeDir()
	if err != nil {
		return "", fmt.Errorf("%w (set TICKETER_CONFIG_DIR instead)", err)
	}
	if old := filepath.Join(filepath.Dir(dir), ".config", "ticketer"); hasScripts(old) && !hasScripts(dir) {
		return old, nil
	}
	return dir, nil
}

func hasScripts(dir string) bool {
	return exists(dir, "config.lua") || exists(dir, "plugins") || exists(dir, "automations")
}

func homeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory: %w", err)
	}
	return filepath.Join(home, ".ticketer"), nil
}

// OldDataDir is where Ticketer 0.1 had its data, and where the Node app before
// it has its own: ~/Library/Application Support/Ticketer on macOS, and
// $XDG_DATA_HOME/Ticketer or ~/.local/share/Ticketer elsewhere.
func OldDataDir() (string, error) {
	if runtime.GOOS != "darwin" {
		if xdg := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(xdg) {
			return filepath.Join(xdg, "Ticketer"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory: %w", err)
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "Ticketer"), nil
	}
	return filepath.Join(home, ".local", "share", "Ticketer"), nil
}

// NodeAppDir is the data directory of the Node app, for the importer.
func NodeAppDir() (string, error) {
	if os.Getenv("TICKETER_DATA_DIR") != "" {
		return DataDir()
	}
	return OldDataDir()
}

// unmoved reports whether old has data that belongs in dir. Move takes the
// database last, so this is true until it is done.
func unmoved(old, dir string) bool {
	return !exists(dir, databaseFile) &&
		(exists(old, databaseFile) || exists(old, "config") && !exists(dir, "config"))
}

// Unmoved returns the old data directory if its data should be moved, and else
// "". If the environment says where the data is, it stays there.
func Unmoved() (string, error) {
	if os.Getenv("TICKETER_DATA_DIR") != "" || os.Getenv(EnvVar(FieldDatabasePath)) != "" {
		return "", nil
	}
	old, err := OldDataDir()
	if err != nil {
		return "", err
	}
	dir, err := homeDir()
	if err != nil || !unmoved(old, dir) {
		return "", err
	}
	return old, nil
}

// MoveData moves the database, the settings and the grants from OldDataDir to
// ~/.ticketer. The caller holds the old directory's lock. After a crash, the
// next call does the rest. The logs stay, and so does everything of the Node app.
//
// It leaves all in place if ~/.ticketer is on another disk, where a move could
// stop halfway through a file, or if the database is a link.
func MoveData() error {
	old, err := Unmoved()
	if err != nil || old == "" {
		return err
	}
	dir, err := homeDir()
	if err != nil {
		return err
	}
	if info, err := os.Lstat(filepath.Join(old, databaseFile)); err == nil && !info.Mode().IsRegular() {
		return nil
	}

	// The Settings page also saves the default path.
	from := Config{DataDir: old}
	settings, err := from.ReadSettings()
	if err != nil {
		return err
	}
	if settings.DatabasePath != nil && *settings.DatabasePath == from.DatabasePath() {
		settings.DatabasePath = nil
		if err := from.SaveSettings(settings); err != nil {
			return err
		}
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating the data directory: %w", err)
	}
	for _, name := range []string{databaseFile + "-wal", databaseFile + "-shm", "config", databaseFile} {
		if !exists(old, name) || name == "config" && exists(dir, name) {
			continue
		}
		err := os.Rename(filepath.Join(old, name), filepath.Join(dir, name))
		if errors.Is(err, syscall.EXDEV) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("moving the data to %s: %w", dir, err)
		}
	}
	return nil
}

// exists also reports true if it can't tell: then using the file says why.
func exists(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name))
	return !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)
}
