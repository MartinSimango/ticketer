//go:build unit

package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	spec "github.com/MartinSimango/ticketer/api"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// pinger is a database that answers with err.
type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

var instance = daemon.Instance{Version: "v1.2.3", PID: 42, StartedAt: time.Date(2026, 12, 29, 18, 57, 21, 0, time.UTC)}

func serve(method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.NewHandler(handler.Services{Instance: instance}, pinger{}).Routes().ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHandler_GetHealth(t *testing.T) {
	rec := serve(http.MethodGet, "/health")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.JSONEq(t, `{"status":"ok","service":"ticketer","version":"v1.2.3","pid":42,"started_at":"2026-12-29T18:57:21.000Z"}`, rec.Body.String())
}

func TestHandler_GetHealth_DatabaseDown(t *testing.T) {
	rec := httptest.NewRecorder()
	handler.NewHandler(handler.Services{Instance: instance}, pinger{errors.New("disk on fire")}).Routes().
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"status":"degraded","service":"ticketer","version":"v1.2.3","pid":42,"started_at":"2026-12-29T18:57:21.000Z"}`, rec.Body.String())
}

func TestHandler_GetOpenapiSpec(t *testing.T) {
	rec := serve(http.MethodGet, "/openapi.yaml")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/yaml", rec.Header().Get("Content-Type"))
	assert.Equal(t, string(spec.Versioned("v1.2.3")), rec.Body.String())
}

func TestHandler_UnroutedRequestsGetJSONErrors(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, code, allow string
		status                          int
	}{
		{name: "unknown path", method: http.MethodGet, path: "/nope", status: 404, code: "not_found"},
		{name: "wrong method", method: http.MethodPost, path: "/health", status: 405, code: "method_not_allowed", allow: "GET, HEAD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(tc.method, tc.path)
			assert.Equal(t, tc.status, rec.Code)
			assert.Equal(t, tc.allow, rec.Header().Get("Allow"))
			assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			var body api.Error
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, tc.code, body.Code)
			assert.NotEmpty(t, body.Message)
		})
	}
}
