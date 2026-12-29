package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

// ListTickets handles GET /api/v1/tickets.
func (h *Handler) ListTickets(w http.ResponseWriter, r *http.Request, params api.ListTicketsParams) {
	out, err := h.svc.Tickets.List(r.Context(), service.TicketFilter{
		Project: deref(params.Project), Status: deref(params.Status), Label: deref(params.Label), Query: deref(params.Q),
	})
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// CreateTicket handles POST /api/v1/tickets.
func (h *Handler) CreateTicket(w http.ResponseWriter, r *http.Request) {
	var in api.TicketCreate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Tickets.Create(r.Context(), in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusCreated, out)
}

// GetTicket handles GET /api/v1/tickets/{id}.
func (h *Handler) GetTicket(w http.ResponseWriter, r *http.Request, id string) {
	out, err := h.svc.Tickets.Get(r.Context(), id)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// UpdateTicket handles PATCH /api/v1/tickets/{id}.
func (h *Handler) UpdateTicket(w http.ResponseWriter, r *http.Request, id string) {
	var in api.TicketUpdate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Tickets.Update(r.Context(), id, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// DeleteTicket handles DELETE /api/v1/tickets/{id}.
func (h *Handler) DeleteTicket(w http.ResponseWriter, r *http.Request, id string) {
	if err := h.svc.Tickets.Delete(r.Context(), id); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MoveTicket handles POST /api/v1/tickets/{id}/move.
func (h *Handler) MoveTicket(w http.ResponseWriter, r *http.Request, id string) {
	var in api.TicketMove
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Tickets.Move(r.Context(), id, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// ListLabels handles GET /api/v1/labels.
func (h *Handler) ListLabels(w http.ResponseWriter, r *http.Request, params api.ListLabelsParams) {
	out, err := h.svc.Tickets.Labels(r.Context(), deref(params.Project))
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// deref is an optional parameter's value, or "" without one.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
