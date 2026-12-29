package middleware

import (
	"mime"
	"net/http"

	"github.com/MartinSimango/ticketer/internal/service"
)

// Body refuses request bodies that aren't JSON or are over limit bytes. When
// the length isn't known in advance, reading past the limit fails with
// *http.MaxBytesError.
func Body(limit int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength == 0 { // -1 means unknown
				next.ServeHTTP(w, r)
				return
			}
			if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, service.CodeUnsupportedMediaType,
					"send the request body as Content-Type: application/json")
				return
			}
			if r.ContentLength > limit {
				err := service.NewTooLargeError(limit, nil)
				writeError(w, http.StatusRequestEntityTooLarge, err.Code, err.Message)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	}
}
