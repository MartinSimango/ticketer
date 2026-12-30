//go:build unit

package ui_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"

	"github.com/MartinSimango/ticketer/apps/web"
	"github.com/MartinSimango/ticketer/internal/ui"
)

const index = `<!doctype html><title>Ticketer</title>`

var built = fstest.MapFS{
	"index.html":              {Data: []byte(index)},
	"logo.svg":                {Data: []byte("<svg/>")},
	"assets/index-Ab12.js":    {Data: []byte("let a")},
	"assets/index-Cd34.css":   {Data: []byte("a{}")},
	"assets/font-Ef56.woff2":  {Data: []byte("font")},
	"assets/_shared-Gh78.js":  {Data: []byte("let b")},
	"assets/thing-Ij90.weird": {Data: []byte("?")},
}

// serve sends a request to the UI. header holds name, value pairs.
func serve(files fs.FS, method, target string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/", nil)
	r.URL.Path = target
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	ui.New(files, web.SecurityHeaders).ServeHTTP(rec, r)
	return rec
}

func TestPages(t *testing.T) {
	for _, path := range []string{
		"/", "/projects", "/projects/", "/projects/WEB", "/projects/WEB/backlog", "/projects/WEB/labels",
		"/search", "/settings", "/no/such/page",
	} {
		t.Run(path, func(t *testing.T) {
			rec := serve(built, "GET", path)
			assert.Equal(t, 200, rec.Code)
			assert.Equal(t, index, rec.Body.String())
			assert.Equal(t, "text/html; charset=utf-8", rec.Header().Get("Content-Type"))
			assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
			assert.NotEmpty(t, rec.Header().Get("ETag"))
		})
	}
}

func TestFiles(t *testing.T) {
	const forever, check = "public, max-age=31536000, immutable", "no-cache"
	for path, want := range map[string]struct{ contentType, cache string }{
		"/logo.svg":                {"image/svg+xml", check},
		"/assets/index-Ab12.js":    {"text/javascript; charset=utf-8", forever},
		"/assets/index-Cd34.css":   {"text/css; charset=utf-8", forever},
		"/assets/font-Ef56.woff2":  {"font/woff2", forever},
		"/assets/_shared-Gh78.js":  {"text/javascript; charset=utf-8", forever},
		"/assets/thing-Ij90.weird": {"application/octet-stream", forever},
	} {
		t.Run(path, func(t *testing.T) {
			rec := serve(built, "GET", path)
			assert.Equal(t, 200, rec.Code)
			assert.Equal(t, string(built[path[1:]].Data), rec.Body.String())
			assert.Equal(t, want.contentType, rec.Header().Get("Content-Type"))
			assert.Equal(t, want.cache, rec.Header().Get("Cache-Control"))
		})
	}
}

func TestHas(t *testing.T) {
	for _, files := range []fs.FS{built, nil} {
		u := ui.New(files, web.SecurityHeaders)
		for _, path := range []string{"/", "/projects/WEB", "/projects/", "/no/such/page", "/assetsy"} {
			assert.True(t, u.Has(path), path)
		}
		for _, path := range []string{
			"/assets/index-Old1.js", "/assets/nope", "/assets/", "/assets", "//assets/nope", "/favicon.ico", "/index.html", "/../ui.go",
		} {
			assert.False(t, u.Has(path), path)
			assert.Equal(t, 404, serve(files, "GET", path).Code, path)
		}
	}
	assert.True(t, ui.New(built, web.SecurityHeaders).Has("/assets/index-Ab12.js"))
	assert.False(t, ui.New(nil, web.SecurityHeaders).Has("/assets/index-Ab12.js"))
}

func TestOnlyGetAndHead(t *testing.T) {
	for _, path := range []string{"/", "/projects/WEB", "/assets/index-Ab12.js"} {
		get, head := serve(built, "GET", path), serve(built, "HEAD", path)
		assert.Equal(t, 200, head.Code)
		assert.Empty(t, head.Body.String())
		assert.Equal(t, get.Header(), head.Header())

		for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
			rec := serve(built, method, path)
			assert.Equal(t, 405, rec.Code, "%s %s", method, path)
			assert.Equal(t, "GET, HEAD", rec.Header().Get("Allow"))
			assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			assert.JSONEq(t, `{"code":"method_not_allowed","message":"`+method+` is not supported here"}`, rec.Body.String())
		}
	}
}

func TestRevalidation(t *testing.T) {
	etag := serve(built, "GET", "/projects").Header().Get("ETag")
	rec := serve(built, "GET", "/settings", "If-None-Match", etag)
	assert.Equal(t, http.StatusNotModified, rec.Code)
	assert.Empty(t, rec.Body.String())
	assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))

	next := fstest.MapFS{"index.html": {Data: []byte("a newer build")}}
	assert.Equal(t, 200, serve(next, "GET", "/", "If-None-Match", etag).Code)
}

func TestSecurityHeaders(t *testing.T) {
	for _, path := range []string{"/", "/projects/WEB", "/logo.svg", "/assets/index-Ab12.js"} {
		h := serve(built, "GET", path).Header()
		csp := h.Get("Content-Security-Policy")
		for _, part := range []string{
			"default-src 'self'", "script-src 'self'", "style-src 'self'",
			"object-src 'none'", "base-uri 'none'", "frame-ancestors 'none'",
		} {
			assert.Contains(t, strings.Split(csp, "; "), part, path)
		}
		assert.NotContains(t, csp, "unsafe")
		assert.Equal(t, "nosniff", h.Get("X-Content-Type-Options"), path)
		assert.Equal(t, "same-origin", h.Get("Referrer-Policy"), path)
		assert.Equal(t, "DENY", h.Get("X-Frame-Options"), path)
	}
}

func TestBuiltWithoutTheUI(t *testing.T) {
	for _, path := range []string{"/", "/projects/WEB/backlog"} {
		rec := serve(nil, "GET", path)
		assert.Equal(t, 404, rec.Code)
		assert.Equal(t, "text/html; charset=utf-8", rec.Header().Get("Content-Type"))
		assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
		assert.NotEmpty(t, rec.Header().Get("Content-Security-Policy"))
		assert.Contains(t, rec.Body.String(), "install.sh | bash")
	}
	assert.Equal(t, 405, serve(nil, "POST", "/").Code)
}
