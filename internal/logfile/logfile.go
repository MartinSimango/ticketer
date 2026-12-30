// Package logfile writes a log file that is replaced when it gets large.
package logfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/MartinSimango/ticketer/internal/osfile"
)

// Writer appends to a file. When a write would take the file over its maximum
// size, the file becomes <path>.1, the one before it <path>.2, and so on, and
// a new file is started. It is safe for concurrent use.
type Writer struct {
	path    string
	maxSize int64
	keep    int

	mu   sync.Mutex
	file *os.File
	size int64
}

// Open opens the log file at path, creating it if needed. keep, at least 1,
// is how many old files to keep.
func Open(path string, maxSize int64, keep int) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating the log directory: %w", err)
	}
	w := &Writer{path: path, maxSize: maxSize, keep: keep}
	if err := w.open(); err != nil {
		return nil, fmt.Errorf("opening the log file: %w", err)
	}
	return w, nil
}

// open switches to the file at w.path. On failure the current one stays.
func (w *Writer) open() error {
	f, err := osfile.Open(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err == nil {
		err = f.Chmod(0o600) // it may have been there before
	}
	if err != nil {
		_ = f.Close()
		return err
	}
	if w.file != nil {
		_ = w.file.Close()
	}
	w.file, w.size = f, info.Size()
	return nil
}

// Write appends p, which is never split over two files.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.size > 0 && w.size+int64(len(p)) > w.maxSize {
		// If this fails, a file that is too large beats losing the log.
		_ = w.rotate()
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *Writer) rotate() error {
	// If the file is gone, there is nothing to move.
	if _, err := os.Stat(w.path); err == nil {
		for i := w.keep; i > 0; i-- {
			from := w.path
			if i > 1 {
				from = w.old(i - 1)
			}
			if err := osfile.Rename(from, w.old(i)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return w.open()
}

func (w *Writer) old(i int) string { return fmt.Sprintf("%s.%d", w.path, i) }

// Close closes the file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.file.Close()
}
