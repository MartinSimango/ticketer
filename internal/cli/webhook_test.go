//go:build unit

package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeWebhooks answers every change of webhook 1, and returns the last body
// it got.
func fakeWebhooks(t *testing.T) *map[string]any {
	t.Helper()
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = io.WriteString(w, `{"id":"1","url":"http://x","event_types":["*"],"header_names":[],"has_secret":true}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(serverEnv, srv.URL)
	return &got
}

func TestWebhook_SecretsAndHeaders(t *testing.T) {
	got := fakeWebhooks(t)
	dir := t.TempDir()
	file := func(name, content string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		return path
	}
	t.Setenv("HOOK_SECRET", "from env ")
	for name, tc := range map[string]struct {
		stdin string
		args  []string
		want  string
	}{
		"typed":            {"typed \n", []string{"--ask-secret"}, `{"secret":"typed "}`},
		"stdin":            {"piped\n", []string{"--secret-file", "-"}, `{"secret":"piped"}`},
		"file":             {"", []string{"--secret-file", file("s", "a\nb\r\n")}, `{"secret":"a\nb"}`},
		"environment":      {"", []string{"--secret-env", "HOOK_SECRET"}, `{"secret":"from env "}`},
		"no secret":        {"", []string{"--no-secret"}, `{"secret":""}`},
		"header file":      {"", []string{"--header-file", file("h", "authorization: Bearer a:b=\r\n\nX-Two:2\n")}, `{"headers":{"Authorization":"Bearer a:b=","X-Two":"2"}}`},
		"header variable":  {"", []string{"--header-env", "X-A=HOOK_SECRET", "--remove-header", "x-b"}, `{"headers":{"X-A":"from env ","X-B":null}}`},
		"typed, in a row":  {"one\ntwo\nthree\n", []string{"--ask-secret", "--ask-header", "X-A", "--ask-header", "X-B"}, `{"secret":"one","headers":{"X-A":"two","X-B":"three"}}`},
		"everything clear": {"", []string{"--project", "", "--to-column", "", "--enabled=false", "--retry-limit", "0", "--event", "ticket.moved,ticket.created"}, `{"project":"","to_column":"","enabled":false,"retry_limit":0,"event_types":["ticket.moved","ticket.created"]}`},
	} {
		t.Run(name, func(t *testing.T) {
			r := onTerminal(tc.stdin, append([]string{"webhook", "update", "1"}, tc.args...)...)
			require.Zero(t, r.code, r.errOut)
			sent, _ := json.Marshal(*got)
			assert.JSONEq(t, tc.want, string(sent))
			assert.Equal(t, "Updated webhook 1, with a secret: http://x\n", r.out)
			for _, secret := range []string{"typed", "piped", "from env", "Bearer", "one", "two", "three"} {
				assert.NotContains(t, r.out+r.errOut, secret)
			}
		})
	}
}

func TestWebhook_GeneratesASecret(t *testing.T) {
	got := fakeWebhooks(t)
	var seen []any
	for range 2 {
		r := onTerminal("", "webhook", "create", "http://x", "--event", "*", "--generate-secret", "--json")
		require.Zero(t, r.code, r.errOut)
		assert.True(t, json.Valid([]byte(r.out)))
		secret := (*got)["secret"].(string)
		assert.Regexp(t, "^[0-9a-f]{64}$", secret)
		assert.Contains(t, r.errOut, "Secret: "+secret+"\n")
		assert.NotContains(t, r.out, secret)
		seen = append(seen, secret)
	}
	assert.NotEqual(t, seen[0], seen[1])
}

// A secret that ends up in the wrong place must not be printed, and a missing
// one must not leave the webhook unsigned.
func TestWebhook_BadSecrets(t *testing.T) {
	got := fakeWebhooks(t)
	empty := filepath.Join(t.TempDir(), "empty")
	require.NoError(t, os.WriteFile(empty, []byte("\n"), 0o600))
	for _, tc := range []struct {
		code int
		args []string
	}{
		{exitError, []string{"--secret-env", "hunter2"}},
		{exitError, []string{"--secret-file", "hunter2"}},
		{exitError, []string{"--secret-file", empty}},
		{exitError, []string{"--secret-file", "-"}},
		{exitError, []string{"--ask-secret"}},
		{exitError, []string{"--ask-header", "X-A"}},
		{exitError, []string{"--header-env", "X-A=hunter2"}},
		{exitUsage, []string{"--header-env", "X-A: hunter2"}},
		{exitUsage, []string{"--secret=hunter2"}},
		{exitUsage, []string{"--header=X-A: hunter2"}},
		{exitUsage, []string{"--header-env", "x-a=PATH", "--header-env", "X-A=PATH"}},
		{exitUsage, []string{"--header-env", "x-a=PATH", "--remove-header", "X-A"}},
	} {
		r := onTerminal("", append([]string{"webhook", "update", "1"}, tc.args...)...)
		assert.Equal(t, tc.code, r.code, tc.args)
		assert.NotContains(t, r.out+r.errOut, "hunter2")
		assert.Nil(t, *got, "nothing was sent")
	}
	r := onTerminal("X-A: 1\nhunter2\n", "webhook", "update", "1", "--header-file", "-")
	assert.Equal(t, result{exitError, "", "ticketer: reading the headers: line 2 isn't like \"Name: value\"\n"}, r)
	r = onTerminal(strings.Repeat("a", 2000)+"\n", "webhook", "update", "1", "--ask-secret")
	assert.Contains(t, r.errOut, "too long to type")
}

func TestExcerpt(t *testing.T) {
	assert.Equal(t, "a b", excerpt("\n\x1b[a\tb\n\n")[1:])
	assert.Equal(t, strings.Repeat("é", 60)+"…", excerpt(strings.Repeat("é", 61)))
}
