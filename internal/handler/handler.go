// Package handler implements the generated api.ServerInterface. Handlers only
// translate between HTTP and the services; the rules live in the services.
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/server/middleware"
	"github.com/MartinSimango/ticketer/internal/service"
)

// Handler holds the services. It gains one field per domain as endpoints are
// added.
type Handler struct{}

var _ api.ServerInterface = (*Handler)(nil)

// NewHandler builds the Handler.
func NewHandler() *Handler { return &Handler{} }

// Routes mounts the generated OpenAPI routes.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	api.HandlerWithOptions(h, api.StdHTTPServerOptions{
		BaseRouter: mux,
		// Bad path or query parameters.
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			h.fail(r.Context(), w, service.NewError(service.CodeBadRequest, err.Error(), err))
		},
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if unrouted, pattern := mux.Handler(r); pattern == "" {
			h.unrouted(w, r, unrouted)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// unrouted answers a request no route matched. The mux would send plain text,
// so its answer is taken for the status and headers only.
func (h *Handler) unrouted(w http.ResponseWriter, r *http.Request, muxAnswer http.Handler) {
	rec := &headerRecorder{header: http.Header{}}
	muxAnswer.ServeHTTP(rec, r)
	if rec.status == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", rec.header.Get("Allow"))
		h.write(w, rec.status, api.Error{Code: "method_not_allowed", Message: r.Method + " is not supported here"})
		return
	}
	h.write(w, http.StatusNotFound, api.Error{Code: string(service.CodeNotFound), Message: "no such endpoint"})
}

// headerRecorder keeps a response's status and headers, and drops its body.
type headerRecorder struct {
	header http.Header
	status int
}

func (r *headerRecorder) Header() http.Header         { return r.header }
func (r *headerRecorder) WriteHeader(status int)      { r.status = status }
func (r *headerRecorder) Write(b []byte) (int, error) { return len(b), nil }

func (h *Handler) write(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Error("failed to write response", "error", err)
	}
}

// fail writes err as the API's error body. Internal errors are logged, and
// their details kept from the caller.
func (h *Handler) fail(ctx context.Context, w http.ResponseWriter, err error) {
	var svcErr *service.Error
	if !errors.As(err, &svcErr) {
		svcErr = service.NewError(service.CodeInternal, "", err)
	}

	var status int
	switch svcErr.Code {
	case service.CodeBadRequest, service.CodeValidationFailed:
		status = http.StatusBadRequest
	case service.CodeNotFound:
		status = http.StatusNotFound
	case service.CodeConflict:
		status = http.StatusConflict
	default:
		slog.ErrorContext(ctx, "request failed", "requestId", middleware.GetRequestID(ctx), "error", err)
		h.write(w, http.StatusInternalServerError,
			api.Error{Code: string(service.CodeInternal), Message: "internal server error"})
		return
	}

	body := api.Error{Code: string(svcErr.Code), Message: svcErr.Message}
	if len(svcErr.Fields) > 0 {
		fields := make([]api.FieldError, len(svcErr.Fields))
		for i, f := range svcErr.Fields {
			fields[i] = api.FieldError{Field: f.Field, Message: f.Message}
		}
		body.Fields = &fields
	}
	h.write(w, status, body)
}
