//go:build unit

package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// follow reads one stream, and returns what it told the caller.
func follow(t *testing.T, ctx context.Context, last string, h http.HandlerFunc, change ...func(*Client)) (id string, got []string, err error) {
	t.Helper()
	srv := httptest.NewServer(h)
	defer srv.Close()
	c, err := New(srv.URL)
	require.NoError(t, err)
	for _, f := range change {
		f(c)
	}
	id, err = c.StreamEvents(ctx, last, func() { got = append(got, "connected") },
		func(e api.Event) { got = append(got, e.Id+" "+string(e.Type)) })
	return id, got, err
}

func streams(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, text)
	}
}

func TestStreamEvents(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	var asked []string
	id, got, err := follow(t, t.Context(), "", func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String(), strings.Join(r.Header.Values("Last-Event-ID"), ","))
		streams("retry: 1000\n\nevent: reset\nid: 4\ndata: {}\n\n: heartbeat\n\n"+
			`id: 5`+"\n"+`data: {"id":"5","type":"ticket.moved","entity_id":"`+long+`"}`+"\n\n"+
			"id: 6\r\n"+`data: {"id":"6","type":"added.later"}`+"\r\n\r\n"+
			"id: 7\n"+`data: {"id":"7","type":"ticket.moved"}`+"\n")(w, r)
	})
	assert.Equal(t, []string{"/api/v1/events/stream", ""}, asked)
	assert.Equal(t, []string{"connected", "5 ticket.moved", "6 added.later"}, got, "7 isn't complete")
	assert.Equal(t, "6", id)
	assert.ErrorContains(t, err, "ended the stream")
	var unreachable *UnreachableError
	assert.ErrorAs(t, err, &unreachable)

	id, _, _ = follow(t, t.Context(), "", streams("event: reset\nid: 4\ndata: {}\n\n"))
	assert.Equal(t, "4", id, "a reset's id counts too")
	id, _, _ = follow(t, t.Context(), "4", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "4", r.Header.Get("Last-Event-ID"))
		streams(": heartbeat\n\n")(w, r)
	})
	assert.Equal(t, "4", id)
}

func TestStreamEvents_Silence(t *testing.T) {
	_, got, err := follow(t, t.Context(), "", func(w http.ResponseWriter, r *http.Request) {
		streams("")(w, r)
		for range 6 { // longer than the silence in all
			_, _ = io.WriteString(w, ": heartbeat\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(300 * time.Millisecond)
		}
		_, _ = fmt.Fprint(w, "id: 1\ndata: {\"id\":\"1\",\"type\":\"ticket.moved\"}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}, func(c *Client) { c.maxSilence = 1500 * time.Millisecond })
	assert.ErrorContains(t, err, "silent")
	assert.Equal(t, []string{"connected", "1 ticket.moved"}, got, "heartbeats keep it open")
}

func TestStreamEvents_Refused(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"unavailable": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"code":"unavailable","message":"too many streams"}`)
		},
		CodeUnexpected: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") },
	} {
		id, got, err := follow(t, t.Context(), "4", h)
		var refused *Error
		require.ErrorAs(t, err, &refused)
		assert.Equal(t, name, refused.Code)
		assert.Equal(t, "4", id)
		assert.Empty(t, got)
	}
}

func TestStreamEvents_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	_, _, err := follow(t, ctx, "", func(w http.ResponseWriter, r *http.Request) {
		streams("")(w, r)
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	})
	assert.ErrorIs(t, err, context.Canceled)
}
