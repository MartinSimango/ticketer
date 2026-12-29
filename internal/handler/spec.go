package handler

import (
	"net/http"

	spec "github.com/MartinSimango/ticketer/api"
)

// GetOpenapiSpec handles GET /openapi.yaml.
func (h *Handler) GetOpenapiSpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(spec.Spec)
}
