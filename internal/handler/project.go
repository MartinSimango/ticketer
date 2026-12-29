package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// ListProjects handles GET /api/v1/projects.
func (h *Handler) ListProjects(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Projects.List(r.Context())
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// CreateProject handles POST /api/v1/projects.
func (h *Handler) CreateProject(w http.ResponseWriter, r *http.Request) {
	var in api.ProjectCreate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Projects.Create(r.Context(), in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusCreated, out)
}

// GetProject handles GET /api/v1/projects/{project}.
func (h *Handler) GetProject(w http.ResponseWriter, r *http.Request, project string) {
	out, err := h.svc.Projects.Get(r.Context(), project)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// UpdateProject handles PATCH /api/v1/projects/{project}.
func (h *Handler) UpdateProject(w http.ResponseWriter, r *http.Request, project string) {
	var in api.ProjectUpdate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Projects.Update(r.Context(), project, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// DeleteProject handles DELETE /api/v1/projects/{project}.
func (h *Handler) DeleteProject(w http.ResponseWriter, r *http.Request, project string) {
	if err := h.svc.Projects.Delete(r.Context(), project); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
