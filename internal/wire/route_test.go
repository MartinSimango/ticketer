//go:build unit

package wire

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	spec "github.com/MartinSimango/ticketer/api"
	"github.com/MartinSimango/ticketer/internal/ui"
)

// answer sends a request through route and returns who answered it, and the
// route it is logged with.
func answer(method, path string) (who, pattern string) {
	says := func(s string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, s) })
	}
	pages := ui.New(fstest.MapFS{
		"index.html":  {Data: []byte("page")},
		"assets/a.js": {Data: []byte("asset")},
	}, []byte("{}"))
	r := httptest.NewRequest(method, "/", nil)
	r.URL.Path = path
	rec := httptest.NewRecorder()
	route(says("api"), says("mcp"), pages).ServeHTTP(rec, r)
	return rec.Body.String(), r.Pattern
}

func TestRoute(t *testing.T) {
	for who, tc := range map[string]struct {
		pattern string
		paths   []string
	}{
		"mcp":   {"/mcp", []string{"/mcp"}},
		"asset": {"/", []string{"/assets/a.js"}},
		"page":  {"/", []string{"/", "/projects/WEB/backlog", "/no/such/page", "/apiary", "/healthy", "/mcps"}},
		"api": {"", []string{
			"/api", "/api/", "/api/v1/projects", "/api/v1/nope", "/api/nope.js", "//api/v1/nope", "/x/../api/nope",
			"/health", "/health/nope", "/openapi.yaml", "/mcp/", "/mcp/anything",
			"/assets/b.js", "/assets/", "/favicon.ico", "/index.html",
		}},
	} {
		for _, path := range tc.paths {
			got, pattern := answer("GET", path)
			assert.Equal(t, who, got, path)
			assert.Equal(t, tc.pattern, pattern, path)
		}
	}
	for _, path := range []string{"/api/v1/projects", "/assets/b.js"} {
		who, _ := answer("POST", path)
		assert.Equal(t, "api", who, path)
	}
}

// A new route missing from notPages would answer with a page.
func TestRoute_LeavesTheSpecsPathsToTheAPI(t *testing.T) {
	var doc struct{ Paths map[string]yaml.Node }
	require.NoError(t, yaml.Unmarshal(spec.Spec, &doc))
	require.NotEmpty(t, doc.Paths)
	for path := range doc.Paths {
		who, _ := answer("GET", path)
		assert.Equal(t, "api", who, path)
	}
}
