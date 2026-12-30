package osfile

import (
	"errors"
	"os"
	"path/filepath"
)

// Open is os.OpenFile, for a file that Rename may move while it is open.
//
// os.OpenFile keeps others from renaming the file, and an os.Root doesn't. It
// doesn't follow a link that leads out of the file's directory.
func Open(name string, flag int, perm os.FileMode) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.OpenFile(filepath.Base(name), flag, perm)
}

// Rename is os.Rename in one directory. Files opened with Open don't stop it:
// an os.Root replaces a file that is open, as Unix does.
func Rename(from, to string) error {
	if filepath.Dir(from) != filepath.Dir(to) {
		return errors.New("osfile.Rename is only for one directory")
	}
	root, err := os.OpenRoot(filepath.Dir(from))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return root.Rename(filepath.Base(from), filepath.Base(to))
}

// Quote is a path in quotes, for a message. No path has quotes in it, and
// strconv.Quote would double each backslash.
func Quote(path string) string { return `"` + path + `"` }
