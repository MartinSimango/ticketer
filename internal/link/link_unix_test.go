//go:build unit && !windows

package link

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// program creates an executable file.
func program(t *testing.T, parts ...string) string {
	t.Helper()
	path := filepath.Join(parts...)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755))
	return path
}

// root is a temporary directory without symbolic links in its path.
func root(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

func TestInstall(t *testing.T) {
	root := root(t)
	exe := program(t, root, "Ticketer.app/Contents/MacOS/ticketer")
	bin := filepath.Join(root, "home", ".local", "bin")

	r, err := Install(exe, bin, "/usr/bin:"+bin)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(bin, "ticketer"), r.Path)
	assert.Equal(t, exe, r.Target)
	assert.True(t, r.OnPath)
	assert.Empty(t, r.HiddenBy)
	assert.Contains(t, r.Message, "If you move or rename the app")
	assert.NotContains(t, r.Message, "not on your PATH")
	target, err := os.Readlink(r.Path)
	require.NoError(t, err)
	assert.Equal(t, exe, target)

	// Again, also when the command that runs is the link.
	again, err := Install(r.Path, bin, "/usr/bin:"+bin)
	require.NoError(t, err)
	assert.Equal(t, r, again)

	// The app moved, so the link is broken.
	moved := program(t, root, "Applications/Ticketer.app/Contents/MacOS/ticketer")
	require.NoError(t, os.Remove(exe))
	r, err = Install(moved, bin, bin)
	require.NoError(t, err)
	target, err = os.Readlink(r.Path)
	require.NoError(t, err)
	assert.Equal(t, moved, target)
	entries, err := os.ReadDir(bin)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary files are left")
}

func TestInstall_ReplacesNothingElse(t *testing.T) {
	root := root(t)
	exe := program(t, root, "Ticketer.app/Contents/MacOS/ticketer")
	script := program(t, root, "ticketer.mjs")
	for name, create := range map[string]func(path string) error{
		"file":             func(path string) error { return os.WriteFile(path, []byte("mine"), 0o755) },
		"directory":        func(path string) error { return os.Mkdir(path, 0o755) },
		"link":             func(path string) error { return os.Symlink(script, path) },
		"broken link":      func(path string) error { return os.Symlink("/nowhere/ticketer", path) },
		"another ticketer": func(path string) error { return os.Symlink(program(t, root, "src/ticketer"), path) },
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			path := filepath.Join(bin, "ticketer")
			require.NoError(t, create(path))
			before, err := os.Lstat(path)
			require.NoError(t, err)
			_, err = Install(exe, bin, bin)
			assert.ErrorContains(t, err, path+" exists, and isn't a link to Ticketer.app")
			after, err := os.Lstat(path)
			require.NoError(t, err)
			assert.True(t, os.SameFile(before, after))
		})
	}
}

func TestInstall_ExplainsPath(t *testing.T) {
	root := root(t)
	exe := program(t, root, "ticketer")
	bin, other := filepath.Join(root, "bin"), filepath.Join(root, "other")
	hidden := program(t, other, "ticketer")

	r, err := Install(exe, bin, "/usr/bin")
	require.NoError(t, err)
	assert.False(t, r.OnPath)
	assert.Contains(t, r.Message, `export PATH="`+bin+`:$PATH"`)
	assert.NotContains(t, r.Message, "move or rename the app")

	r, err = Install(exe, bin, strings.Join([]string{other, bin}, ":"))
	require.NoError(t, err)
	assert.True(t, r.OnPath)
	assert.Equal(t, hidden, r.HiddenBy)
	assert.Contains(t, r.Message, hidden)

	r, err = Install(exe, bin, strings.Join([]string{bin, other}, ":"))
	require.NoError(t, err)
	assert.Empty(t, r.HiddenBy)
}

func TestLoginPath(t *testing.T) {
	shell := filepath.Join(t.TempDir(), "shell")
	write := func(script string) {
		require.NoError(t, os.WriteFile(shell, []byte("#!/bin/sh\n"+script), 0o755))
	}
	t.Setenv("SHELL", shell)
	t.Setenv("PATH", "/usr/bin:/bin")

	write(`echo "Welcome back"; PATH=/from/profile:$PATH; export PATH; shift 3; eval "$1"`)
	assert.Equal(t, "/from/profile:/usr/bin:/bin", LoginPath(t.Context()))
	write("exit 1")
	assert.Equal(t, "/usr/bin:/bin", LoginPath(t.Context()))
	t.Setenv("SHELL", "/nowhere")
	assert.Equal(t, "/usr/bin:/bin", LoginPath(t.Context()))
}

func TestRemove(t *testing.T) {
	root := root(t)
	exe, other := program(t, root, "ticketer"), program(t, root, "other", "ticketer")
	bin := filepath.Join(root, "bin")
	path := filepath.Join(bin, "ticketer")

	r, err := Remove(exe, bin)
	require.NoError(t, err)
	assert.Equal(t, &Removal{Path: path, Message: "There is no " + path + ", so nothing was changed."}, r)

	_, err = Install(exe, bin, bin)
	require.NoError(t, err)
	r, err = Remove(other, bin)
	require.NoError(t, err)
	assert.Equal(t, &Removal{Path: path, Message: path + " isn't a link to this ticketer, so nothing was changed."}, r)
	assert.FileExists(t, path)

	r, err = Remove(path, bin) // the command that runs is the link
	require.NoError(t, err)
	assert.Equal(t, &Removal{Path: path, Removed: true, Message: "Removed the link " + path + "."}, r)
	assert.NoFileExists(t, path)
	assert.FileExists(t, exe)

	r, err = Remove(exe, root) // the program itself, not a link
	require.NoError(t, err)
	assert.False(t, r.Removed)
	assert.FileExists(t, exe)

	t.Setenv("HOME", root)
	r, err = Remove(exe, "")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, ".local", "bin", "ticketer"), r.Path)
}
