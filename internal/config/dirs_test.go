//go:build unit

package config_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// newHome makes the default directories those of a new home directory. It
// returns the old and the new data directory, neither of which exists.
func newHome(t *testing.T) (old, dir string) {
	t.Helper()
	isolate(t)
	home := t.TempDir()
	testsupport.SetHome(t, home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("TICKETER_DATA_DIR", "")
	t.Setenv("TICKETER_CONFIG_DIR", "")
	old = filepath.Join(home, ".local", "share", "Ticketer")
	if runtime.GOOS == "darwin" {
		old = filepath.Join(home, "Library", "Application Support", "Ticketer")
	}
	return old, filepath.Join(home, ".ticketer")
}

// write makes files whose content is their name.
func write(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(name), 0o600))
	}
}

func dataDir(t *testing.T) string {
	t.Helper()
	dir, err := config.DataDir()
	require.NoError(t, err)
	return dir
}

func TestDirs(t *testing.T) {
	t.Run("a new installation", func(t *testing.T) {
		_, dir := newHome(t)
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, dir, cfg.DataDir)
		assert.Equal(t, dir, cfg.ConfigDir)
		assert.Equal(t, filepath.Join(dir, "ticketer.db"), cfg.DatabasePath())
		require.NoError(t, config.MoveData())
		assert.NoDirExists(t, dir)
	})

	t.Run("the Node app's data is not Ticketer's", func(t *testing.T) {
		old, dir := newHome(t)
		write(t, old, "tickets.db", "settings.json")
		assert.Equal(t, dir, dataDir(t))
		require.NoError(t, config.MoveData())
		assert.NoDirExists(t, dir)
		source, err := config.NodeAppDir()
		require.NoError(t, err)
		assert.Equal(t, old, source)
		t.Setenv("TICKETER_DATA_DIR", testsupport.Path("/else/where"))
		source, err = config.NodeAppDir()
		require.NoError(t, err)
		assert.Equal(t, testsupport.Path("/else/where"), source)
	})

	t.Run("scripts stay in ~/.config/ticketer", func(t *testing.T) {
		_, dir := newHome(t)
		before := filepath.Join(filepath.Dir(dir), ".config", "ticketer")
		configDir := func() string {
			cfg, err := config.Load()
			require.NoError(t, err)
			return cfg.ConfigDir
		}
		require.NoError(t, os.MkdirAll(before, 0o700))
		assert.Equal(t, dir, configDir(), "it is empty")
		write(t, before, "plugins/a.lua")
		write(t, dir, "ticketer.db")
		assert.Equal(t, before, configDir())
		write(t, dir, "automations/a.lua")
		assert.Equal(t, dir, configDir(), "there are scripts in both")
	})
}

func TestMoveData(t *testing.T) {
	ours := []string{"ticketer.db", "ticketer.db-wal", "ticketer.db-shm", "config/plugins.json"}
	assertMoved := func(t *testing.T, old, dir string) {
		t.Helper()
		for _, name := range ours {
			b, err := os.ReadFile(filepath.Join(dir, name))
			require.NoError(t, err)
			assert.Equal(t, name, string(b))
			assert.NoFileExists(t, filepath.Join(old, name))
		}
		assert.Equal(t, dir, dataDir(t))
	}

	t.Run("moves what is Ticketer's", func(t *testing.T) {
		old, dir := newHome(t)
		others := []string{"tickets.db", "tickets.db-wal", "settings.json", "runtime/server.json", "logs/ticketer.log"}
		write(t, old, append(others, ours...)...)
		assert.Equal(t, old, dataDir(t), "until it is moved")
		require.NoError(t, config.MoveData())
		assertMoved(t, old, dir)
		for _, name := range others {
			assert.FileExists(t, filepath.Join(old, name))
			assert.NoFileExists(t, filepath.Join(dir, name))
		}
		info, err := os.Stat(dir)
		require.NoError(t, err)
		testsupport.AssertPrivate(t, info)
		require.NoError(t, config.MoveData(), "again")
	})

	t.Run("goes on after a crash", func(t *testing.T) {
		for done := range 4 {
			old, dir := newHome(t)
			write(t, old, ours...)
			require.NoError(t, os.MkdirAll(dir, 0o700))
			for _, name := range []string{"ticketer.db-wal", "ticketer.db-shm", "config"}[:done] {
				require.NoError(t, os.Rename(filepath.Join(old, name), filepath.Join(dir, name)))
			}
			assert.Equal(t, old, dataDir(t))
			require.NoError(t, config.MoveData())
			assertMoved(t, old, dir)
		}
	})

	t.Run("next to scripts that are there already", func(t *testing.T) {
		old, dir := newHome(t)
		write(t, old, ours...)
		write(t, dir, "plugins/a.lua")
		require.NoError(t, config.MoveData())
		assertMoved(t, old, dir)
	})

	t.Run("settings", func(t *testing.T) {
		for name, tc := range map[string]struct{ path, want string }{
			"the default database": {"OLD/ticketer.db", "NEW/ticketer.db"},
			"another in there":     {"OLD/other.db", "OLD/other.db"},
			"another elsewhere":    {"/data/x.db", "/data/x.db"},
		} {
			t.Run(name, func(t *testing.T) {
				old, dir := newHome(t)
				in := func(path string) string {
					d, base := filepath.Split(path)
					return filepath.Join(map[string]string{"OLD/": old, "NEW/": dir, "/data/": testsupport.Path("/data")}[d], base)
				}
				write(t, old, "ticketer.db")
				writeSettings(t, old, `{"port":8001,"database_path":"`+slashes(in(tc.path))+`"}`)
				require.NoError(t, config.MoveData())
				cfg, err := config.Load()
				require.NoError(t, err)
				assert.Equal(t, dir, cfg.DataDir)
				assert.Equal(t, 8001, cfg.Port)
				assert.Equal(t, in(tc.want), cfg.DatabasePath())
			})
		}

		t.Run("alone", func(t *testing.T) {
			old, dir := newHome(t)
			writeSettings(t, old, `{"port":8001,"database_path":"`+slashes("/data/x.db")+`"}`)
			assert.Equal(t, old, dataDir(t))
			require.NoError(t, config.MoveData())
			assert.Equal(t, dir, dataDir(t))
			assert.FileExists(t, filepath.Join(dir, "config", "settings.json"))
		})

		t.Run("broken", func(t *testing.T) {
			old, dir := newHome(t)
			write(t, old, "ticketer.db")
			writeSettings(t, old, `{`)
			assert.ErrorContains(t, config.MoveData(), "settings file")
			assert.NoDirExists(t, dir)
		})
	})

	t.Run("never replaces a database", func(t *testing.T) {
		old, dir := newHome(t)
		write(t, old, ours...)
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "ticketer.db"), []byte("new"), 0o600))
		assert.Equal(t, dir, dataDir(t))
		require.NoError(t, config.MoveData())
		b, err := os.ReadFile(filepath.Join(dir, "ticketer.db"))
		require.NoError(t, err)
		assert.Equal(t, "new", string(b))
		assert.FileExists(t, filepath.Join(old, "ticketer.db"))
	})

	t.Run("stays where the environment or a link says", func(t *testing.T) {
		old, dir := newHome(t)
		write(t, old, ours...)
		for _, env := range []string{"TICKETER_DATA_DIR", "TICKETER_DATABASE"} {
			t.Setenv(env, filepath.Join(old, map[string]string{"TICKETER_DATABASE": "ticketer.db"}[env]))
			require.NoError(t, config.MoveData())
			assert.Equal(t, old, dataDir(t))
			t.Setenv(env, "")
		}
		elsewhere := filepath.Join(t.TempDir(), "x.db")
		require.NoError(t, os.Rename(filepath.Join(old, "ticketer.db"), elsewhere))
		require.NoError(t, os.Symlink(elsewhere, filepath.Join(old, "ticketer.db")))
		require.NoError(t, config.MoveData())
		assert.Equal(t, old, dataDir(t))
		assert.NoDirExists(t, dir)
	})

	t.Run("the old name of the directory leads to the new one", func(t *testing.T) {
		old, dir := newHome(t)
		write(t, old, ours...)
		t.Setenv("TICKETER_DATA_DIR", old)
		assert.Equal(t, old, dataDir(t))
		t.Setenv("TICKETER_DATA_DIR", "")
		require.NoError(t, config.MoveData())
		t.Setenv("TICKETER_DATA_DIR", old)
		assert.Equal(t, dir, dataDir(t))
		write(t, old, "ticketer.db")
		assert.Equal(t, old, dataDir(t), "someone put a database there again")
	})
}
