//go:build unit

package osfile

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRename_FilesInUse(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "from"), filepath.Join(dir, "to")
	require.NoError(t, os.WriteFile(to, []byte("old"), 0o600))

	replaced, err := Open(to, os.O_RDONLY, 0)
	require.NoError(t, err)
	defer func() { _ = replaced.Close() }()
	moved, err := Open(from, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	require.NoError(t, err)
	defer func() { _ = moved.Close() }()
	_, err = moved.WriteString("new")
	require.NoError(t, err)

	require.NoError(t, Rename(from, to))
	_, err = moved.WriteString(", and more")
	require.NoError(t, err)
	b, err := os.ReadFile(to)
	require.NoError(t, err)
	assert.Equal(t, "new, and more", string(b))
	b, err = io.ReadAll(replaced)
	require.NoError(t, err)
	assert.Equal(t, "old", string(b))
	assert.NoFileExists(t, from)
}

func TestOpen_SaysWhatIsMissing(t *testing.T) {
	_, err := Open(filepath.Join(t.TempDir(), "x"), os.O_RDONLY, 0)
	assert.ErrorIs(t, err, os.ErrNotExist)
	_, err = Open(filepath.Join(t.TempDir(), "no", "x"), os.O_RDONLY, 0)
	assert.ErrorIs(t, err, os.ErrNotExist)
}
