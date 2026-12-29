//go:build unit

package middleware_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/MartinSimango/ticketer/internal/server/middleware"
)

// reached answers 200, so any other status came from the middleware.
var reached = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

func TestGuard_Host(t *testing.T) {
	h := middleware.Guard(7331, nil)(reached)
	for host, want := range map[string]int{
		"localhost:7331":      200,
		"LOCALHOST:7331":      200,
		"127.0.0.1:7331":      200,
		"[::1]:7331":          200,
		"":                    403,
		"localhost":           403,
		"localhost:80":        403,
		"evil.test:7331":      403,
		"localhost.evil:7331": 403,
		"127.0.0.2:7331":      403,
		"0.0.0.0:7331":        403,
		"192.168.1.5:7331":    403,
	} {
		t.Run(host, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.Host = host
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			assert.Equal(t, want, rec.Code)
			if want == 403 {
				assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
				assert.JSONEq(t, `{"code":"forbidden","message":"requests must be addressed to localhost:7331, 127.0.0.1:7331 or [::1]:7331"}`, rec.Body.String())
			}
		})
	}
}

func TestGuard_Origin(t *testing.T) {
	const dev = "http://localhost:5173"
	h := middleware.Guard(7331, []string{dev})(reached)
	for _, tc := range []struct {
		name    string
		origins []string
		want    int
		cors    string
	}{
		{"none, as from the CLI", nil, 200, ""},
		{"same origin", []string{"http://127.0.0.1:7331"}, 200, ""},
		{"same origin by another name", []string{"http://localhost:7331"}, 200, ""},
		{"same origin over IPv6", []string{"http://[::1]:7331"}, 200, ""},
		{"allowed", []string{dev}, 200, dev},
		{"foreign", []string{"https://evil.test"}, 403, ""},
		{"another local port", []string{"http://localhost:3000"}, 403, ""},
		{"another scheme", []string{"https://localhost:7331"}, 403, ""},
		{"starts like ours", []string{"http://localhost:7331.evil.test"}, 403, ""},
		{"null", []string{"null"}, 403, ""},
		{"empty", []string{""}, 403, ""},
		{"several", []string{dev, "https://evil.test"}, 403, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
				r := httptest.NewRequest(method, "http://127.0.0.1:7331/", nil)
				if tc.origins != nil {
					r.Header["Origin"] = tc.origins
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
				assert.Equal(t, tc.want, rec.Code, method)
				assert.Equal(t, tc.cors, rec.Header().Get("Access-Control-Allow-Origin"), method)
				assert.Equal(t, "Origin", rec.Header().Get("Vary"), method)
				if tc.want == 403 {
					assert.Contains(t, rec.Body.String(), `"code":"forbidden"`)
				}
			}
		})
	}
}

func TestGuard_Preflight(t *testing.T) {
	const dev = "http://localhost:5173"
	h := middleware.Guard(7331, []string{dev})(reached)
	preflight := func(origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("OPTIONS", "http://127.0.0.1:7331/api/v1/tickets/X", nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("Access-Control-Request-Method", "PATCH")
		r.Header.Set("Access-Control-Request-Headers", "content-type")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	rec := preflight(dev)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, dev, rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Contains(t, rec.Header().Get("Access-Control-Allow-Methods"), "PATCH")
	assert.Equal(t, "content-type", rec.Header().Get("Access-Control-Allow-Headers"))

	rec = preflight("https://evil.test")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	for name := range rec.Header() {
		assert.False(t, strings.HasPrefix(name, "Access-Control-"), name)
	}
}

func TestBody(t *testing.T) {
	const limit = 10
	read := middleware.Body(limit)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			var tooLarge *http.MaxBytesError
			assert.ErrorAs(t, err, &tooLarge)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	for _, tc := range []struct {
		name, contentType, body string
		chunked                 bool
		status                  int
		code                    string
	}{
		{name: "no body", status: 200},
		{name: "JSON", contentType: "application/json", body: `{}`, status: 200},
		{name: "JSON with a charset", contentType: "Application/JSON; charset=utf-8", body: `{}`, status: 200},
		{name: "at the limit", contentType: "application/json", body: `"12345678"`, status: 200},
		{name: "over the limit", contentType: "application/json", body: `"123456789"`, status: 413, code: "payload_too_large"},
		{name: "over the limit, length unknown", contentType: "application/json", body: `"123456789"`, chunked: true, status: http.StatusTeapot},
		{name: "no type", body: `{}`, status: 415, code: "unsupported_media_type"},
		{name: "no type, length unknown", body: `{}`, chunked: true, status: 415, code: "unsupported_media_type"},
		{name: "a form", contentType: "application/x-www-form-urlencoded", body: `a=b`, status: 415, code: "unsupported_media_type"},
		{name: "plain text", contentType: "text/plain", body: `{}`, status: 415, code: "unsupported_media_type"},
		{name: "a lookalike", contentType: "application/jsonp", body: `{}`, status: 415, code: "unsupported_media_type"},
		{name: "malformed type", contentType: ";", body: `{}`, status: 415, code: "unsupported_media_type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			if tc.chunked {
				r.ContentLength = -1
			}
			if tc.contentType != "" {
				r.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()
			read.ServeHTTP(rec, r)
			assert.Equal(t, tc.status, rec.Code)
			if tc.code != "" {
				assert.Contains(t, rec.Body.String(), `"code":"`+tc.code+`"`)
			}
		})
	}
}
