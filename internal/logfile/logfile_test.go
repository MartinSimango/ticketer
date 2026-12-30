//go:build unit

package logfile_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/logfile"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

func open(t *testing.T, path string, maxSize int64, keep int) *logfile.Writer {
	t.Helper()
	w, err := logfile.Open(path, maxSize, keep)
	require.NoError(t, err)
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func write(t *testing.T, w *logfile.Writer, s string) {
	t.Helper()
	n, err := w.Write([]byte(s))
	require.NoError(t, err)
	assert.Equal(t, len(s), n)
}

// files returns the content of each file in the directory, by name.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	out := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		require.NoError(t, err)
		out[e.Name()] = string(b)
		info, err := e.Info()
		require.NoError(t, err)
		testsupport.AssertPrivate(t, info)
	}
	return out
}

func TestWriter_Rotates(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	w := open(t, filepath.Join(dir, "a.log"), 10, 2)
	write(t, w, "one--\n")
	write(t, w, "1--\n") // exactly full
	assert.Equal(t, map[string]string{"a.log": "one--\n1--\n"}, files(t, dir))
	write(t, w, "two--\n")
	assert.Equal(t, map[string]string{"a.log": "two--\n", "a.log.1": "one--\n1--\n"}, files(t, dir))
	write(t, w, "three\n")
	write(t, w, "four, longer than the limit\n") // a line is never split
	write(t, w, "five\n")
	assert.Equal(t, map[string]string{
		"a.log": "five\n", "a.log.1": "four, longer than the limit\n", "a.log.2": "three\n",
	}, files(t, dir))
}

func TestWriter_ContinuesAnExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.log")
	require.NoError(t, os.WriteFile(path, []byte("before\n"), 0o644))
	w := open(t, path, 10, 2)
	write(t, w, "a\n")
	write(t, w, "b\n")
	assert.Equal(t, map[string]string{"a.log": "b\n", "a.log.1": "before\na\n"}, files(t, dir))
}

func TestWriter_KeepsWritingWhenItCantRotate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.log")
	// A directory that isn't empty can't be replaced by a file.
	require.NoError(t, os.MkdirAll(filepath.Join(path+".1", "x"), 0o700))
	w := open(t, path, 4, 1)
	write(t, w, "one\n")
	write(t, w, "two\n")
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "one\ntwo\n", string(b))
}

func TestWriter_StartsANewFileWhenItsOwnWasRemoved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.log")
	w := open(t, path, 4, 2)
	write(t, w, "one\n")
	require.NoError(t, os.Remove(path))
	write(t, w, "two\n")
	assert.Equal(t, map[string]string{"a.log": "two\n"}, files(t, dir))
}

func TestWriter_Concurrent(t *testing.T) {
	dir := t.TempDir()
	w := open(t, filepath.Join(dir, "a.log"), 500, 100)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			for j := range 50 {
				_, err := fmt.Fprintf(w, "line %02d-%02d\n", i, j)
				assert.NoError(t, err)
			}
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for name, content := range files(t, dir) {
		assert.LessOrEqual(t, len(content), 500, name)
		for line := range strings.Lines(content) {
			assert.Len(t, line, len("line 00-00\n"))
			seen[line] = true
		}
	}
	assert.Len(t, seen, 1000, "no line is lost or cut")
}
