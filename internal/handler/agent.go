package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// ListAgentRuns handles GET /api/v1/agent-runs.
func (h *Handler) ListAgentRuns(w http.ResponseWriter, r *http.Request, params api.ListAgentRunsParams) {
	out, err := h.svc.Agents.List(r.Context(), deref(params.Project), deref(params.Ticket), params.Active != nil && *params.Active)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// StopAgentRun handles POST /api/v1/agent-runs/{id}/stop.
func (h *Handler) StopAgentRun(w http.ResponseWriter, r *http.Request, id string) {
	out, err := h.svc.Starter.StopAgent(r.Context(), id)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// GetProjectUsage handles GET /api/v1/projects/{project}/usage.
func (h *Handler) GetProjectUsage(w http.ResponseWriter, r *http.Request, project api.ProjectRef) {
	out, err := h.svc.Agents.Usage(r.Context(), project)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}
