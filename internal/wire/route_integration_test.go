//go:build integration

package wire

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/apps/web"
	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/mcp"
	"github.com/MartinSimango/ticketer/internal/server"
	"github.com/MartinSimango/ticketer/internal/ui"
)

// The real handlers behind all of the server's middleware.
func TestRoute_InTheServer(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())

	files := fstest.MapFS{
		"index.html":           {Data: []byte("the app")},
		"assets/index-Ab12.js": {Data: []byte("let a")},
	}
	routes := route(handler.NewHandler(handler.Services{}, nil).Routes(), mcp.NewHandler(mcp.Services{}, "test"),
		ui.New(files, web.SecurityHeaders))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- server.New(routes, config.Config{Port: port}).Run(ctx) }()
	defer func() {
		cancel()
		assert.NoError(t, <-done)
	}()
	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", addr)
		if err == nil {
			c.Close()
		}
		return err == nil
	}, 5*time.Second, 5*time.Millisecond)

	const html, js, json = "text/html; charset=utf-8", "text/javascript; charset=utf-8", "application/json"
	const forever = "public, max-age=31536000, immutable"
	for name, tc := range map[string]struct {
		method, path       string
		header             []string
		status             int
		contentType, cache string
		body               string
	}{
		// What a browser sends when an address is typed in or a link followed.
		"index": {path: "/", header: []string{"Sec-Fetch-Mode", "navigate", "Sec-Fetch-Site", "cross-site"},
			status: 200, contentType: html, cache: "no-cache", body: "the app"},
		"deep link": {path: "/projects/WEB/backlog?label=a.b", status: 200, contentType: html, cache: "no-cache", body: "the app"},
		"asset":     {path: "/assets/index-Ab12.js", status: 200, contentType: js, cache: forever, body: "let a"},
		"asset, own origin": {path: "/assets/index-Ab12.js", header: []string{"Origin", "http://" + addr},
			status: 200, contentType: js, cache: forever, body: "let a"},
		"missing asset":    {path: "/assets/index-Old1.js", status: 404, contentType: json, body: `"code":"not_found"`},
		"unknown API path": {path: "/api/v1/nope", status: 404, contentType: json, body: `"code":"not_found"`},
		"MCP":              {path: "/mcp", status: 405, contentType: "text/plain; charset=utf-8", body: "Method Not Allowed"},
		"below MCP":        {path: "/mcp/anything", status: 404, contentType: json, body: `"code":"not_found"`},
		"wrong API method": {method: "DELETE", path: "/health", status: 405, contentType: json, body: `"code":"method_not_allowed"`},
		"write to a page":  {method: "DELETE", path: "/projects", status: 405, contentType: json, body: `"code":"method_not_allowed"`},
		"spec":             {path: "/openapi.yaml", status: 200, contentType: "application/yaml", body: "openapi: 3.0.3"},
		"foreign host":     {path: "/", header: []string{"Host", "evil.test"}, status: 403, contentType: json, body: `"code":"forbidden"`},
		"foreign origin":   {path: "/", header: []string{"Origin", "http://evil.test"}, status: 403, contentType: json, body: `"code":"forbidden"`},
	} {
		t.Run(name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, "http://"+addr+tc.path, nil)
			require.NoError(t, err)
			for i := 0; i < len(tc.header); i += 2 {
				if tc.header[i] == "Host" {
					req.Host = tc.header[i+1]
				}
				req.Header.Set(tc.header[i], tc.header[i+1])
			}
			res, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)

			assert.Equal(t, tc.status, res.StatusCode)
			assert.Equal(t, tc.contentType, res.Header.Get("Content-Type"))
			assert.Equal(t, tc.cache, res.Header.Get("Cache-Control"))
			assert.Contains(t, string(body), tc.body)
			if tc.cache != "" {
				assert.Contains(t, res.Header.Get("Content-Security-Policy"), "default-src 'self'")
				assert.Equal(t, "nosniff", res.Header.Get("X-Content-Type-Options"))
			}
		})
	}
}
