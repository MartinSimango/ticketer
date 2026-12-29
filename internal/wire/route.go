package wire

import (
	"net/http"
	"path"
	"strings"

	"github.com/MartinSimango/ticketer/internal/mcp"
	"github.com/MartinSimango/ticketer/internal/ui"
)

// notPages lists the paths that belong to programs. Nothing at or below them
// is ever answered with a page of the web UI.
var notPages = []string{"/api", "/health", "/openapi.yaml", mcp.Path}

// route decides who answers a request: the MCP server, the web UI, or else the
// API, which has a JSON 404 for what nobody knows. It isn't a ServeMux because
// that would set the route that the API's requests are logged with.
func route(api, agents http.Handler, pages *ui.UI) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == mcp.Path:
			r.Pattern = mcp.Path // for the log
			agents.ServeHTTP(w, r)
		case mayBePage(r.URL.Path) && pages.Has(r.URL.Path):
			r.Pattern = "/"
			pages.ServeHTTP(w, r)
		default:
			api.ServeHTTP(w, r)
		}
	})
}

func mayBePage(urlPath string) bool {
	below := path.Clean(urlPath) + "/"
	for _, p := range notPages {
		if strings.HasPrefix(below, p+"/") {
			return false
		}
	}
	return true
}
