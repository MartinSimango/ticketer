//go:build !windows

package osfile

import (
	"os"
	"strconv"
)

// Open is os.OpenFile, for a file that Rename may move while it is open.
func Open(name string, flag int, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(name, flag, perm)
}

// Rename is os.Rename. Files opened with Open don't stop it.
func Rename(from, to string) error { return os.Rename(from, to) }

// Quote is a path in quotes, for a message.
func Quote(path string) string { return strconv.Quote(path) }
