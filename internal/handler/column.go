package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// ListColumns handles GET /api/v1/projects/{project}/columns.
func (h *Handler) ListColumns(w http.ResponseWriter, r *http.Request, project string) {
	out, err := h.svc.Columns.List(r.Context(), project)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// CreateColumn handles POST /api/v1/projects/{project}/columns.
func (h *Handler) CreateColumn(w http.ResponseWriter, r *http.Request, project string) {
	var in api.ColumnCreate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Columns.Create(r.Context(), project, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusCreated, out)
}

// ReorderColumns handles PUT /api/v1/projects/{project}/columns/order.
func (h *Handler) ReorderColumns(w http.ResponseWriter, r *http.Request, project string) {
	var in api.ColumnOrder
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Columns.Reorder(r.Context(), project, in.Slugs)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// UpdateColumn handles PATCH /api/v1/projects/{project}/columns/{slug}.
func (h *Handler) UpdateColumn(w http.ResponseWriter, r *http.Request, project string, slug string) {
	var in api.ColumnUpdate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Columns.Update(r.Context(), project, slug, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// DeleteColumn handles DELETE /api/v1/projects/{project}/columns/{slug}.
func (h *Handler) DeleteColumn(w http.ResponseWriter, r *http.Request, project string, slug string, params api.DeleteColumnParams) {
	if err := h.svc.Columns.Delete(r.Context(), project, slug, deref(params.MoveTo)); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
