package handler

import (
	"log/slog"
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// GetHealth handles GET /health.
func (h *Handler) GetHealth(w http.ResponseWriter, r *http.Request) {
	status := api.Ok
	if err := h.db.Ping(r.Context()); err != nil {
		slog.ErrorContext(r.Context(), "database check failed", "error", err)
		status = api.Degraded
	}
	h.write(w, http.StatusOK, api.Health{Status: status, Service: "ticketer"})
}
