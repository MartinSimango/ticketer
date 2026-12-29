// Package testsupport holds helpers shared by the tests.
package testsupport

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/storage"
)

// NewStore opens a fresh, migrated database that goes away with the test.
func NewStore(t testing.TB) *storage.Store {
	t.Helper()
	s, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "ticketer.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}
