//go:build integration

package main_test

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// channelConsumer sends the events it gets to a channel.
type channelConsumer chan api.Event

func (c channelConsumer) Name() string { return "test" }

func (c channelConsumer) Handle(_ context.Context, e api.Event) error {
	c <- e
	return nil
}

// TestServe_KilledBeforeDispatch kills the daemon right after it answered a
// change, while a consumer it knows still has to get the event.
func TestServe_KilledBeforeDispatch(t *testing.T) {
	dir, got := t.TempDir(), make(channelConsumer, 10)
	dispatch := func() (stop func()) {
		store, err := storage.Open(t.Context(), filepath.Join(dir, "ticketer.db"))
		require.NoError(t, err)
		d := events.NewDispatcher(store, time.Hour, got)
		require.NoError(t, d.Start(t.Context()))
		return func() { d.Stop(); _ = store.Close() }
	}
	dispatch()() // registers the consumer

	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	cmd, out := command(t, port, "serve")
	cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+dir)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	require.Eventually(t, func() bool {
		res, err := http.Get(base + "/health")
		if err == nil {
			res.Body.Close()
		}
		return err == nil
	}, 10*time.Second, 20*time.Millisecond)
	res, err := http.Post(base+"/api/v1/projects", "application/json", strings.NewReader(`{"key":"WEB","name":"Web"}`))
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	require.NoError(t, cmd.Process.Signal(syscall.SIGKILL))
	require.Error(t, cmd.Wait(), "output:\n%s", out)
	require.Empty(t, got, "not delivered yet")

	defer dispatch()()
	select {
	case e := <-got:
		assert.Equal(t, api.ProjectCreated, e.Type)
		assert.Equal(t, "1", e.Id)
	case <-time.After(10 * time.Second):
		t.Fatal("the event was lost")
	}
}
