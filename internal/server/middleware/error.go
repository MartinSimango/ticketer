package middleware

import (
	"encoding/json"
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

// writeError answers with the API's error body.
func writeError(w http.ResponseWriter, status int, code service.Code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.Error{Code: string(code), Message: message})
}
