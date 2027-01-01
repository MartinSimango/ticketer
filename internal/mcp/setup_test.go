//go:build unit || integration

package mcp_test

import (
	"context"
	"io"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/mcp"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// newServices builds the services on an empty database.
func newServices(t testing.TB) mcp.Services { return servicesOn(testsupport.NewStore(t)) }

// servicesOn builds the services, without actions.
func servicesOn(store *storage.Store) mcp.Services {
	return mcp.Services{
		Projects:  service.NewProjectService(store),
		Columns:   service.NewColumnService(store),
		Sources:   service.NewSourceService(store),
		Questions: service.NewQuestionService(store),
		Tickets:   service.NewTicketService(store),
		Events:    service.NewEventService(store),
	}
}

// newServer serves MCP over HTTP, without the daemon's middleware.
func newServer(t testing.TB, svc mcp.Services) *httptest.Server {
	srv := httptest.NewServer(mcp.NewHandler(svc, "v0.0.0-test"))
	t.Cleanup(srv.Close)
	return srv
}

// at is a Bridge.Daemon for a daemon that is always at url.
func at(url string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return url, nil }
}

// startBridge runs a bridge and returns a client of it. The bridge must quit
// by itself when the test closes its input.
func startBridge(t testing.TB, daemon func(context.Context) (string, error)) *stdioClient {
	t.Helper()
	inReader, in := io.Pipe()
	out, outWriter := io.Pipe()
	done := make(chan error, 1)
	bridge := mcp.Bridge{Daemon: daemon}
	go func() { done <- bridge.Run(context.Background(), inReader, outWriter) }()
	t.Cleanup(func() {
		in.Close()
		select {
		case err := <-done:
			assert.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Error("the bridge didn't quit when its input closed")
		}
	})
	return newStdioClient(t, in, out)
}

// connect returns an initialized client of a new, empty server.
func connect(t testing.TB) *stdioClient {
	t.Helper()
	c := startBridge(t, at(newServer(t, newServices(t)).URL))
	c.initialize()
	return c
}

// text returns the result's only text.
func (r toolResult) text(t testing.TB) string {
	t.Helper()
	require.Len(t, r.Content, 1)
	require.Equal(t, "text", r.Content[0].Type)
	return r.Content[0].Text
}
