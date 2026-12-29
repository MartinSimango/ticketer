package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// GetHealth handles GET /health.
func (h *Handler) GetHealth(w http.ResponseWriter, _ *http.Request) {
	h.write(w, http.StatusOK, api.Health{Status: api.Ok, Service: "ticketer"})
}
