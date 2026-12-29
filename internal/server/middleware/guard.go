package middleware

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/MartinSimango/ticketer/internal/service"
)

// Guard keeps web pages from using the API, which has no authentication and
// which any page in the user's browser can send requests to.
//
//   - The Host must be this server. A page can point its own domain at
//     127.0.0.1 (DNS rebinding), but the browser still sends that domain.
//   - The Origin, if there is one, must be this server or in allowedOrigins.
//     Browsers send it with every write and every cross-origin fetch; other
//     clients don't send it.
//
// Only allowedOrigins get CORS headers.
func Guard(port int, allowedOrigins []string) Middleware {
	var hosts, own []string
	for _, name := range []string{"localhost", "127.0.0.1", "[::1]"} {
		host := name + ":" + strconv.Itoa(port)
		hosts = append(hosts, host)
		own = append(own, "http://"+host)
	}
	wrongHost := fmt.Sprintf("requests must be addressed to %s, %s or %s", hosts[0], hosts[1], hosts[2])

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("Vary", "Origin")
			if !slices.Contains(hosts, strings.ToLower(r.Host)) {
				writeError(w, http.StatusForbidden, service.CodeForbidden, wrongHost)
				return
			}
			origins := r.Header.Values("Origin")
			if len(origins) == 0 || len(origins) == 1 && slices.Contains(own, origins[0]) {
				next.ServeHTTP(w, r)
				return
			}
			if len(origins) > 1 || !slices.Contains(allowedOrigins, origins[0]) {
				writeError(w, http.StatusForbidden, service.CodeForbidden,
					"web pages from this origin can't use the API; add it to allowed_origins in the settings to let them")
				return
			}

			w.Header().Set("Access-Control-Allow-Origin", origins[0])
			w.Header().Set("Access-Control-Expose-Headers", "X-Request-Id")
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, PATCH, DELETE")
				if asked := r.Header.Get("Access-Control-Request-Headers"); asked != "" {
					w.Header().Set("Access-Control-Allow-Headers", asked)
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
