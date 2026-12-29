package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/server/middleware"
)

const (
	// heartbeat is how long a stream is silent at most. Writing also finds
	// out about clients that vanished.
	heartbeat = 15 * time.Second
	// streamWriteTimeout is how long a client may take to accept a write. It
	// is ample on one machine, a client that is cut off loses nothing, and
	// one that has stopped reading can hold up the shutdown for this long.
	streamWriteTimeout = time.Second
)

// StreamEvents handles GET /api/v1/events/stream.
func (h *Handler) StreamEvents(w http.ResponseWriter, r *http.Request, params api.StreamEventsParams) {
	ctx := r.Context()
	stream, err := h.svc.Streams.Open(ctx, deref(params.LastEventID), deref(params.Project))
	if err != nil {
		h.fail(ctx, w, err)
		return
	}
	defer stream.Close()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // for reverse proxies
	if r.Method == http.MethodHead {
		return
	}

	conn := http.NewResponseController(w)
	allowTime := func() { _ = conn.SetWriteDeadline(time.Now().Add(streamWriteTimeout)) }
	defer allowTime() // for the server to end the response
	send := func(format string, args ...any) error {
		allowTime()
		if _, err := fmt.Fprintf(w, format, args...); err != nil {
			return err
		}
		return conn.Flush()
	}

	// How soon browsers reconnect; some would wait for 5 seconds.
	start := "retry: 1000\n\n"
	if last, reset := stream.Reset(); reset {
		start += "event: reset\nid: " + last + "\ndata: {}\n\n"
	}
	err = send("%s", start)
	for err == nil {
		err = sendNext(ctx, stream.Next, send)
	}
	// Otherwise the client has gone or the stream has ended.
	if ctx.Err() == nil && errors.Is(err, errReading) {
		slog.ErrorContext(ctx, "event stream failed", "requestId", middleware.GetRequestID(ctx), "error", err)
	}
}

var errReading = errors.New("can't read events")

// sendNext sends the next event, or a heartbeat if there is none for a while.
func sendNext(ctx context.Context, next func(context.Context) (api.Event, error), send func(string, ...any) error) error {
	wait, cancel := context.WithTimeout(ctx, heartbeat)
	defer cancel()
	e, err := next(wait)
	switch {
	case err == nil:
		data, err := json.Marshal(e)
		if err != nil {
			return fmt.Errorf("%w: %w", errReading, err)
		}
		return send("id: %s\ndata: %s\n\n", e.Id, data)
	case wait.Err() != nil && ctx.Err() == nil:
		return send(": heartbeat\n\n")
	case err == io.EOF:
		return err
	}
	return fmt.Errorf("%w: %w", errReading, err)
}
