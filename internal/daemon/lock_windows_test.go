//go:build unit

package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
)

func TestLock_LeavesTheFileReadable(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	l := acquire(t, cfg)
	path := filepath.Join(cfg.DataDir, stateFile)
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"command":"serve"`)

	f, err := os.Open(path)
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	free, err := flock(f, false)
	require.NoError(t, err)
	assert.False(t, free)
	require.NoError(t, l.Release())
	free, err = flock(f, false)
	require.NoError(t, err)
	assert.True(t, free)
}

func TestRequestStop(t *testing.T) {
	a := acquire(t, config.Config{DataDir: t.TempDir()})
	// The event is named after the process and its start. The clock can stand
	// still for some milliseconds, and here both have the same process.
	for !time.Now().After(a.Instance().StartedAt) {
		time.Sleep(time.Millisecond)
	}
	b := acquire(t, config.Config{DataDir: t.TempDir()})
	require.False(t, a.Instance().StartedAt.Equal(b.Instance().StartedAt))
	ctxA, cancelA := a.Context(t.Context())
	defer cancelA()
	ctxB, cancelB := b.Context(t.Context())
	defer cancelB()

	require.NoError(t, a.Instance().RequestStop())
	select {
	case <-ctxA.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("nobody noticed the request")
	}
	assert.NoError(t, ctxB.Err(), "another one was stopped")

	cancelA()
	require.NoError(t, a.Release())
	assert.NoError(t, a.Instance().RequestStop(), "it is gone already")
}
