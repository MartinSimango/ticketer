//go:build unit

package client_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func newClient(t *testing.T, h http.HandlerFunc, opts ...client.Option) *client.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := client.New(srv.URL+"/", opts...)
	require.NoError(t, err)
	return c
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestClient_SendsWhatItIsGiven(t *testing.T) {
	var got *http.Request
	var body []byte
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"id":"WEB-001"}`)
	})
	title := "a\n\"b\""
	ticket, err := c.UpdateTicket(t.Context(), "a/b?c#d %", api.TicketUpdate{Title: &title})
	require.NoError(t, err)
	assert.Equal(t, "WEB-001", ticket.Id)
	assert.Equal(t, "PATCH", got.Method)
	assert.Equal(t, "/api/v1/tickets/a%2Fb%3Fc%23d%20%25", got.URL.EscapedPath())
	assert.Equal(t, "application/json", got.Header.Get("Content-Type"))
	assert.JSONEq(t, `{"title":"a\n\"b\""}`, string(body), "only the fields that are set")

	c = newClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		_, _ = io.WriteString(w, `[]`)
	})
	q := "a&b=c;d+e #ü"
	_, err = c.ListTickets(t.Context(), api.ListTicketsParams{Q: &q})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"q": {q}}, map[string][]string(got.URL.Query()))
}

func TestClient_WithAnswers(t *testing.T) {
	const body = `[{"key":"WEB","added_later":1}]` + "\n"
	var got []string
	c := newClient(t, answer(200, body), client.WithAnswers(func(b []byte) { got = append(got, string(b)) }))
	projects, err := c.ListProjects(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "WEB", projects[0].Key)
	assert.Equal(t, []string{body}, got)
}

func TestClient_Errors(t *testing.T) {
	c := newClient(t, answer(400, `{"code":"validation_failed","message":"title is required","fields":[{"field":"title","message":"title is required"}]}`))
	_, err := c.CreateTicket(t.Context(), api.TicketCreate{})
	assert.Equal(t, &client.Error{Status: 400, Code: "validation_failed", Message: "title is required",
		Fields: []api.FieldError{{Field: "title", Message: "title is required"}}}, err)

	for name, h := range map[string]http.HandlerFunc{
		"HTML":            answer(200, "<html>"),
		"an error page":   answer(502, "Bad Gateway"),
		"JSON of another": answer(404, `{"error":"no"}`),
		"a redirect":      func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) },
		"nothing":         answer(200, ""),
	} {
		t.Run(name, func(t *testing.T) {
			c := newClient(t, h)
			_, err := c.GetTicket(t.Context(), "WEB-001")
			var e *client.Error
			require.ErrorAs(t, err, &e)
			assert.Equal(t, client.CodeUnexpected, e.Code)
			require.ErrorAs(t, c.DeleteTicket(t.Context(), "WEB-001"), &e)
			assert.Equal(t, client.CodeUnexpected, e.Code)
		})
	}
	assert.NoError(t, newClient(t, answer(204, "")).DeleteTicket(t.Context(), "WEB-001"))
}

func TestClient_Unreachable(t *testing.T) {
	srv := httptest.NewServer(answer(200, ""))
	srv.Close()
	stopped, err := client.New(srv.URL)
	require.NoError(t, err)
	hangsUp := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close()
	})
	cutsShort := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, `{"id":`)
	})
	secret := "secret"
	for name, tc := range map[string]struct {
		c           *client.Client
		unsureWrite bool
	}{"stopped": {stopped, false}, "hangs up": {hangsUp, true}, "cuts short": {cutsShort, true}} {
		t.Run(name, func(t *testing.T) {
			var e *client.UnreachableError
			_, err := tc.c.ListTickets(t.Context(), api.ListTicketsParams{Q: &secret})
			require.ErrorAs(t, err, &e)
			assert.False(t, e.Unsure, "a read changes nothing")
			assert.Contains(t, err.Error(), tc.c.URL())
			assert.NotContains(t, err.Error(), secret)
			_, err = tc.c.CreateTicket(t.Context(), api.TicketCreate{})
			require.ErrorAs(t, err, &e)
			assert.Equal(t, tc.unsureWrite, e.Unsure)
		})
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = stopped.ListProjects(ctx)
	require.ErrorIs(t, err, context.Canceled)
	var e *client.UnreachableError
	assert.NotErrorAs(t, err, &e, "the caller gave up")
}

func TestNew_RefusesBadAddresses(t *testing.T) {
	for _, address := range []string{"", "127.0.0.1:7331", "localhost:7331", "ftp://x", "http://", "http://:80", "http://a@b", "http://x?y", "http://x#y", "http://x y"} {
		_, err := client.New(address)
		assert.Error(t, err, address)
	}
}

func TestFind(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir(), Port: 4321}
	_, err := client.Find(cfg.DataDir)
	assert.ErrorIs(t, err, client.ErrNotRunning)

	for command, want := range map[string]string{daemon.CommandServe: "http://127.0.0.1:4321", daemon.CommandImport: ""} {
		lock, err := daemon.Acquire(cfg, command, "test")
		require.NoError(t, err)
		got, err := client.Find(cfg.DataDir)
		assert.Equal(t, want, got)
		assert.Equal(t, want == "", err != nil, "an import has no API")
		require.NoError(t, lock.Release())
	}
}
