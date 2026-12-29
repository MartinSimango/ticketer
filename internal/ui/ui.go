// Package ui serves the web UI, a single-page app, next to the API.
package ui

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// assets is where Vite puts the files with a hash of their contents in their
// name, so what one of them holds never changes.
const assets = "/assets/"

// contentTypes are set here because the mime package's depend on the machine.
var contentTypes = map[string]string{
	".css":         "text/css; charset=utf-8",
	".gif":         "image/gif",
	".html":        "text/html; charset=utf-8",
	".ico":         "image/x-icon",
	".jpg":         "image/jpeg",
	".js":          "text/javascript; charset=utf-8",
	".json":        "application/json",
	".map":         "application/json",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".txt":         "text/plain; charset=utf-8",
	".wasm":        "application/wasm",
	".webmanifest": "application/manifest+json",
	".webp":        "image/webp",
	".woff2":       "font/woff2",
}

//go:embed notbuilt.html
var notBuilt []byte

type file struct {
	contentType, cache, etag string
	content                  []byte
}

func newFile(urlPath string, content []byte) *file {
	f := &file{
		contentType: "application/octet-stream",
		cache:       "no-cache", // keep it, but ask each time whether it changed
		etag:        fmt.Sprintf(`"%x"`, sha256.Sum256(content)),
		content:     content,
	}
	if t, ok := contentTypes[path.Ext(urlPath)]; ok {
		f.contentType = t
	}
	if strings.HasPrefix(urlPath, assets) {
		f.cache = "public, max-age=31536000, immutable"
	}
	return f
}

// UI is the web UI's HTTP handler. Ask Has first: other paths aren't its own.
type UI struct {
	built   bool
	files   map[string]*file // by URL path
	page    *file            // the answer for every page
	headers map[string]string
}

// New prepares the built UI in files, which is nil if there is none: then the
// pages say how to build it. securityHeaders is a JSON object. New panics if
// either is unusable, since they are part of the program.
func New(files fs.FS, securityHeaders []byte) *UI {
	u := &UI{built: files != nil, files: map[string]*file{}}
	if err := json.Unmarshal(securityHeaders, &u.headers); err != nil {
		panic(fmt.Errorf("the web UI's security headers: %w", err))
	}
	if !u.built {
		u.page = newFile("/index.html", notBuilt)
		return u
	}
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := fs.ReadFile(files, name)
		u.files["/"+name] = newFile("/"+name, content)
		return err
	})
	if err != nil {
		panic(fmt.Errorf("the web UI's files: %w", err))
	}
	u.page = u.files["/index.html"]
	if u.page == nil {
		panic("the web UI has no index.html")
	}
	delete(u.files, "/index.html") // its address is /
	return u
}

// Has reports whether a URL path is a file or a page of the UI. The app does
// its own routing, so any path may be a page. One with an extension is a
// missing file, though, and a page in its place would only hide that.
func (u *UI) Has(urlPath string) bool { return u.find(urlPath) != nil }

func (u *UI) find(urlPath string) *file {
	if f, ok := u.files[urlPath]; ok {
		return f
	}
	if clean := path.Clean(urlPath); path.Ext(clean) != "" || strings.HasPrefix(clean+"/", assets) {
		return nil
	}
	return u.page
}

// ServeHTTP answers with a file or a page.
func (u *UI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f := u.find(r.URL.Path)
	if f == nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.Set("Allow", "GET, HEAD")
		h.Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(api.Error{Code: "method_not_allowed", Message: r.Method + " is not supported here"})
		return
	}
	for name, value := range u.headers {
		h.Set(name, value)
	}
	h.Set("Content-Type", f.contentType)
	h.Set("Cache-Control", f.cache)
	if !u.built {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(f.content)
		return
	}
	h.Set("ETag", f.etag)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.content))
}
