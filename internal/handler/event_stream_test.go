//go:build unit

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// What a stream sends, byte for byte. Time is virtual, and a goroutine left
// behind fails the test.
func TestStreamEvents_Format(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "ticketer.db"))
		require.NoError(t, err)
		store.OneConnection()
		defer store.Close()
		dispatcher := events.NewDispatcher(store, 24*time.Hour)
		require.NoError(t, dispatcher.Start(t.Context()))
		defer dispatcher.Stop()
		routes := handler.NewHandler(handler.Services{Streams: service.NewEventStreamService(store, dispatcher)}, store).Routes()

		ctx, disconnect := context.WithCancel(t.Context())
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() {
			defer close(done)
			routes.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/events/stream", nil))
		}()
		time.Sleep(20 * time.Second)
		p, err := service.NewProjectService(store).Create(t.Context(), api.ProjectCreate{Key: "WEB", Name: "two\nlines"})
		require.NoError(t, err)
		time.Sleep(31 * time.Second)
		disconnect()
		<-done

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		list, err := service.NewEventService(store).List(t.Context(), service.EventFilter{})
		require.NoError(t, err)
		data, err := list[0].Data.MarshalJSON()
		require.NoError(t, err)
		assert.Equal(t, "retry: 1000\n\n"+
			"event: reset\nid: 0\ndata: {}\n\n"+
			": heartbeat\n\n"+
			"id: 1\ndata: "+`{"data":`+string(data)+`,"depth":0,"entity_id":"`+p.Id+`","id":"1","origin":"api","project":"WEB",`+
			`"timestamp":"`+list[0].Timestamp+`","type":"project.created","version":1}`+"\n\n"+
			": heartbeat\n\n"+
			": heartbeat\n\n", rec.Body.String())

		rec = httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/api/v1/events/stream", nil))
		assert.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"), "HEAD answers and ends")
	})
}
