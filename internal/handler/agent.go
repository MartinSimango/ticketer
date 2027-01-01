package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// ListAgentRuns handles GET /api/v1/agent-runs.
func (h *Handler) ListAgentRuns(w http.ResponseWriter, r *http.Request, params api.ListAgentRunsParams) {
	out, err := h.svc.Agents.List(r.Context(), deref(params.Project), deref(params.Ticket))
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}
