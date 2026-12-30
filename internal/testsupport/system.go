package testsupport

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
)

// SetHome changes the home directory, for this process and those it starts.
func SetHome(t testing.TB, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir) // on Windows
}

// Path is an absolute path of this system for one of Unix: on Windows, /a/b.db
// is C:\a\b.db.
func Path(path string) string {
	if runtime.GOOS == "windows" && filepath.VolumeName(path) == "" {
		return `C:` + filepath.FromSlash(path)
	}
	return path
}

// AssertPrivate checks that only its owner can use a file or directory. Windows
// has no such modes: there, what is in a user's folder is private already.
func AssertPrivate(t testing.TB, info fs.FileInfo) {
	t.Helper()
	if runtime.GOOS != "windows" {
		assert.Zero(t, info.Mode().Perm()&0o077, "%s has mode %v", info.Name(), info.Mode())
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm()&0o600, info.Name())
	}
}

// What this system says about files that aren't there, in the last or in an
// earlier part of the path, and about a port that nobody listens on.
var (
	NoFile      = syscall.ENOENT.Error()
	NoDirectory = syscall.ENOTDIR.Error()
	Refused     = refused().Error()
)

func refused() syscall.Errno {
	if runtime.GOOS == "windows" {
		return 10061 // WSAECONNREFUSED, which isn't what syscall calls ECONNREFUSED
	}
	return syscall.ECONNREFUSED
}
