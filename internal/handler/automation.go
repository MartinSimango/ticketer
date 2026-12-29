package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

// ListAutomations handles GET /api/v1/automations.
func (h *Handler) ListAutomations(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Automations.List(r.Context())
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// GetAutomation handles GET /api/v1/automations/{automation}.
func (h *Handler) GetAutomation(w http.ResponseWriter, r *http.Request, name api.AutomationName) {
	out, err := h.svc.Automations.Get(r.Context(), name)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// EnableAutomation handles POST /api/v1/automations/{automation}/enable.
func (h *Handler) EnableAutomation(w http.ResponseWriter, r *http.Request, name api.AutomationName) {
	var in api.PluginEnable
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Automations.Enable(r.Context(), name, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// DisableAutomation handles POST /api/v1/automations/{automation}/disable.
func (h *Handler) DisableAutomation(w http.ResponseWriter, r *http.Request, name api.AutomationName) {
	out, err := h.svc.Automations.Disable(r.Context(), name)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// ReloadAutomation handles POST /api/v1/automations/{automation}/reload.
func (h *Handler) ReloadAutomation(w http.ResponseWriter, r *http.Request, name api.AutomationName) {
	out, err := h.svc.Automations.Reload(r.Context(), name)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// ReloadAutomations handles POST /api/v1/automations/reload.
func (h *Handler) ReloadAutomations(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Automations.ReloadAll(r.Context())
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// ListAutomationRuns handles GET /api/v1/automation-runs.
func (h *Handler) ListAutomationRuns(w http.ResponseWriter, r *http.Request, params api.ListAutomationRunsParams) {
	filter := service.RunFilter{Automation: deref(params.Automation), Rule: deref(params.Rule), Before: deref(params.Before), Limit: params.Limit}
	if params.Status != nil {
		filter.Status = *params.Status
	}
	out, err := h.svc.Automations.Runs(r.Context(), filter)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}
