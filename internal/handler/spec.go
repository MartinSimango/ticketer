package handler

import "net/http"

// GetOpenapiSpec handles GET /openapi.yaml. The spec has the daemon's version.
func (h *Handler) GetOpenapiSpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(h.spec)
}
