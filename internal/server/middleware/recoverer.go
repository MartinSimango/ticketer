package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
)

// Recoverer turns a panic into a logged JSON 500, so one bad request can't
// take the daemon down.
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v) // net/http's own way to drop a connection
			}
			slog.ErrorContext(r.Context(), "panic serving request",
				"requestId", GetRequestID(r.Context()),
				"panic", fmt.Sprint(v),
				"stack", string(debug.Stack()),
			)
			if sw.status != 0 {
				return // too late to change the response
			}
			sw.Header().Set("Content-Type", "application/json")
			sw.WriteHeader(http.StatusInternalServerError)
			_, _ = sw.Write([]byte(`{"code":"internal","message":"internal server error"}`))
		}()
		next.ServeHTTP(sw, r)
	})
}
