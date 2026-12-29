package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

// ListEvents handles GET /api/v1/events.
func (h *Handler) ListEvents(w http.ResponseWriter, r *http.Request, params api.ListEventsParams) {
	filter := service.EventFilter{
		After: deref(params.After), Project: deref(params.Project), EntityID: deref(params.EntityId), Limit: params.Limit,
	}
	if params.Type != nil {
		filter.Type = *params.Type
	}
	out, err := h.svc.Events.List(r.Context(), filter)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}
