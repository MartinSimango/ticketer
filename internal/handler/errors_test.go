//go:build unit

package handler

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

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
