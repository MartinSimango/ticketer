//go:build unit

package handler

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/service"
)

func TestHandler_Fail(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{"not found", service.NewError(service.CodeNotFound, `ticket "X" not found`, nil), 404,
			`{"code":"not_found","message":"ticket \"X\" not found"}`},
		{"conflict", service.NewError(service.CodeConflict, "key taken", nil), 409,
			`{"code":"conflict","message":"key taken"}`},
		{"bad request", service.NewError(service.CodeBadRequest, "bad", nil), 400,
			`{"code":"bad_request","message":"bad"}`},
		{"validation names its fields",
			service.NewValidationError(service.FieldError{Field: "title", Message: "title is required"}), 400,
			`{"code":"validation_failed","message":"title is required","fields":[{"field":"title","message":"title is required"}]}`},
		{"forbidden", service.NewError(service.CodeForbidden, "no", nil), 403,
			`{"code":"forbidden","message":"no"}`},
		{"too large", service.NewTooLargeError(5<<20, nil), 413,
			`{"code":"payload_too_large","message":"request body is larger than 5 MiB"}`},
		{"media type", service.NewError(service.CodeUnsupportedMediaType, "JSON only", nil), 415,
			`{"code":"unsupported_media_type","message":"JSON only"}`},
		{"wrapped service error", fmt.Errorf("ctx: %w", service.NewError(service.CodeNotFound, "gone", nil)), 404,
			`{"code":"not_found","message":"gone"}`},
		{"unknown errors don't leak", errors.New("secret path /x"), 500,
			`{"code":"internal","message":"internal server error"}`},
		{"internal errors don't leak", service.NewError(service.CodeInternal, "secret", errors.New("db")), 500,
			`{"code":"internal","message":"internal server error"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			NewHandler(Services{}, nil).fail(t.Context(), rec, tc.err)
			assert.Equal(t, tc.status, rec.Code)
			assert.JSONEq(t, tc.body, rec.Body.String())
		})
	}
}

// When the length isn't known in advance, only reading finds a body too large.
func TestDecode_TooLarge(t *testing.T) {
	for name, body := range map[string]string{
		"within the value": `{"title":"` + strings.Repeat("x", 100) + `"}`,
		"after the value":  `{}` + strings.Repeat(" ", 100),
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			r := httptest.NewRequest("POST", "/", nil)
			r.Body = http.MaxBytesReader(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)).Body, 50)
			var svcErr *service.Error
			require.ErrorAs(t, decode(r, &map[string]any{}), &svcErr)
			assert.Equal(t, service.CodePayloadTooLarge, svcErr.Code)
		})
	}
}
