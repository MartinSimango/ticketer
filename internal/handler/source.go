package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// ListSources handles GET /api/v1/projects/{project}/sources.
func (h *Handler) ListSources(w http.ResponseWriter, r *http.Request, project string) {
	out, err := h.svc.Sources.List(r.Context(), project)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// CreateSource handles POST /api/v1/projects/{project}/sources.
func (h *Handler) CreateSource(w http.ResponseWriter, r *http.Request, project string) {
	var in api.SourceCreate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Sources.Create(r.Context(), project, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusCreated, out)
}

// UpdateSource handles PATCH /api/v1/projects/{project}/sources/{source}.
func (h *Handler) UpdateSource(w http.ResponseWriter, r *http.Request, project string, source string) {
	var in api.SourceUpdate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Sources.Update(r.Context(), project, source, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// DeleteSource handles DELETE /api/v1/projects/{project}/sources/{source}.
func (h *Handler) DeleteSource(w http.ResponseWriter, r *http.Request, project string, source string) {
	if err := h.svc.Sources.Delete(r.Context(), project, source); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
