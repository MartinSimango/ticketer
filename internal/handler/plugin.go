package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// ListPlugins handles GET /api/v1/plugins.
func (h *Handler) ListPlugins(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Plugins.List()
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// GetPlugin handles GET /api/v1/plugins/{plugin}.
func (h *Handler) GetPlugin(w http.ResponseWriter, r *http.Request, plugin api.PluginName) {
	out, err := h.svc.Plugins.Get(plugin)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// EnablePlugin handles POST /api/v1/plugins/{plugin}/enable.
func (h *Handler) EnablePlugin(w http.ResponseWriter, r *http.Request, plugin api.PluginName) {
	var in api.PluginEnable
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Plugins.Enable(r.Context(), plugin, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// DisablePlugin handles POST /api/v1/plugins/{plugin}/disable.
func (h *Handler) DisablePlugin(w http.ResponseWriter, r *http.Request, plugin api.PluginName) {
	out, err := h.svc.Plugins.Disable(r.Context(), plugin)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// ReloadPlugin handles POST /api/v1/plugins/{plugin}/reload.
func (h *Handler) ReloadPlugin(w http.ResponseWriter, r *http.Request, plugin api.PluginName) {
	out, err := h.svc.Plugins.Reload(r.Context(), plugin)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// ReloadPlugins handles POST /api/v1/plugins/reload.
func (h *Handler) ReloadPlugins(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Plugins.ReloadAll(r.Context())
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// RunScript handles POST /api/v1/scripts/run.
func (h *Handler) RunScript(w http.ResponseWriter, r *http.Request) {
	var in api.ScriptRun
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Plugins.Run(r.Context(), in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// ListActions handles GET /api/v1/actions.
func (h *Handler) ListActions(w http.ResponseWriter, _ *http.Request) {
	h.write(w, http.StatusOK, h.svc.Actions.List())
}

// RunAction handles POST /api/v1/actions/{action}/run.
func (h *Handler) RunAction(w http.ResponseWriter, r *http.Request, action string) {
	var in api.ActionRun
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Actions.Run(r.Context(), action, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}
