package middleware

import (
	"log/slog"
	"net/http"
	"time"
)

// Logging logs one structured line per request. It logs the matched route
// pattern (e.g. "GET /tickets/{id}"), never the concrete path or query, so
// what people search for stays out of the logs.
//
// The router sets r.Pattern on the request it is given, so no middleware
// between Logging and the router may replace the request.
func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)

		route := r.Pattern
		if route == "" {
			route = "<unmatched>"
		}
		status := sw.status
		if status == 0 {
			status = http.StatusOK // net/http sends 200 when a handler writes nothing
		}
		slog.InfoContext(r.Context(), "request",
			"requestId", GetRequestID(r.Context()),
			"method", r.Method,
			"route", route,
			"status", status,
			"duration", time.Since(start).String(),
		)
	})
}
