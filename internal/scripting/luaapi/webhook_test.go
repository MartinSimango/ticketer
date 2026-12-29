//go:build unit

package luaapi_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/scripting"
)

// request is what a receiver got.
type request struct {
	method, path, body string
	header             http.Header
}

// receive starts a receiver on this computer, outside of any bubble. It
// returns its URL, the permission for it, and the requests it gets.
func receive(t *testing.T, answer http.HandlerFunc) (base, permission string, got chan request) {
	t.Helper()
	got = make(chan request, 100)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- request{r.Method, r.URL.String(), string(body), r.Header}
		if answer != nil {
			answer(w, r)
		}
	}))
	t.Cleanup(s.Close)
	u, err := url.Parse(s.URL)
	require.NoError(t, err)
	return s.URL, "network:" + u.Host, got
}

func TestPost(t *testing.T) {
	base, permission, got := receive(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	bubble(t, func(t *testing.T, f *fixture) {
		call := fmt.Sprintf(`ticketer.note(ticketer.webhook.post(%q, { text = "a < b", list = { 1, 2.5, true }, empty = {} }))`, base+"/hook?token=x")
		s := f.run("without", append([]string{"network:127.0.0.1", "network:localhost:1"}, all...), call)
		assert.Equal(t, scripting.StateFailed, s.State)
		assert.Contains(t, s.Error, `has no permission "`+permission+`"`)
		assert.Empty(t, got)

		f.running("with", []string{permission}, call)
		assert.Equal(t, []any{map[string]any{"status": 202.0, "body": `{"ok":true}`}}, f.taken())
		r := <-got
		assert.Equal(t, "POST /hook?token=x", r.method+" "+r.path)
		assert.JSONEq(t, `{"text":"a < b","list":[1,2.5,true],"empty":{}}`, r.body)
		assert.Equal(t, "application/json", r.header.Get("Content-Type"))
		assert.Equal(t, "Ticketer/test", r.header.Get("User-Agent"))
	})
}

func TestPost_Failures(t *testing.T) {
	elsewhere, _, reached := receive(t, nil)
	base, permission, got := receive(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, elsewhere, http.StatusTemporaryRedirect)
		case "/error":
			http.Error(w, "what you sent", http.StatusInternalServerError)
		case "/large":
			_, _ = w.Write(make([]byte, 100<<10))
		case "/broken":
			panic(http.ErrAbortHandler)
		}
	})
	bubble(t, func(t *testing.T, f *fixture) {
		permissions := []string{permission, "network:169.254.169.254", fmt.Sprintf("network:localhost:%d", ownPort), "network:0.0.0.0"}
		post := func(url, payload string) []any {
			t.Helper()
			f.running("a", permissions, fmt.Sprintf(`local answer, err = ticketer.webhook.post(%q, %s)
				ticketer.note(answer and #answer.body, err)`, url, payload))
			return f.taken()
		}
		assert.Equal(t, []any{nil, "the receiver answered 307; redirects are not followed"}, post(base+"/redirect", `{}`))
		assert.Empty(t, reached, "it followed a redirect to a host without permission")
		assert.Equal(t, []any{nil, "the receiver answered 500"}, post(base+"/error", `{}`))
		assert.Equal(t, []any{64.0 * 1024, nil}, post(base+"/large", `{ "a list" }`))
		broken := post(base+"/broken?token=secret", `{}`)
		require.Len(t, broken, 2)
		assert.Nil(t, broken[0])
		assert.NotContains(t, broken[1], "secret")

		// The permission doesn't open what is closed to everyone.
		for url, reason := range map[string]string{
			"http://169.254.169.254/latest":             "link-local",
			"http://0.0.0.0":                            "unspecified",
			fmt.Sprintf("http://localhost:%d", ownPort): "Ticketer itself",
		} {
			res := post(url, `{}`)
			require.Len(t, res, 2, url)
			assert.Contains(t, res[1], reason)
		}

		for len(got) > 0 {
			<-got
		}
		for args, want := range map[string]string{
			`nil, {}`:                                   "argument 1 of ticketer.webhook.post must be a text",
			`"` + base + `"`:                            "argument 2 of ticketer.webhook.post must be a table",
			`"` + base + `", "text"`:                    "must be a table",
			`"` + base + `", { x = 0/0 }`:               "infinite or not a number",
			`"` + base + `", { x = print }`:             "can't be used here",
			`"` + base + `", { x = ("x"):rep(6e6) }`:    "larger than 5 MiB",
			`"http://127.0.0.1", {}`:                    `no permission "network:127.0.0.1"`,
			`"http://[::1]:80", {}`:                     `no permission "network:[::1]"`,
			`"http://127.0.0.1.:80", {}`:                `no permission`,
			`"http://example.com@evil.invalid:80/", {}`: "username or password",
		} {
			s := f.run("b", permissions, "assert(ticketer.webhook.post("+args+"))")
			assert.Equal(t, scripting.StateFailed, s.State, args)
			assert.Contains(t, s.Error, want, args)
		}
		assert.Empty(t, got)
	})
}

// Real time, because that is what a request waits in.
func TestPost_SlowReceiver(t *testing.T) {
	base, permission, _ := receive(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	f := setup(t, safehttp.Options{Timeout: 50 * time.Millisecond})
	defer f.stop()
	f.running("a", []string{permission}, fmt.Sprintf(`ticketer.note(ticketer.webhook.post(%q, {}))`, base))
	notes := f.taken()
	require.GreaterOrEqual(t, len(notes), 2)
	assert.Nil(t, notes[0])
	assert.Contains(t, notes[1], "no answer within 50ms")
}

// A receiver that is down for a while gets everything in the end.
func TestPost_RetriedByTheEvent(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	base, permission, got := receive(t, func(w http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	bubble(t, func(t *testing.T, f *fixture) {
		f.running("a", append([]string{permission}, reader...), fmt.Sprintf(
			`ticketer.on("ticket.created", function(e) assert(ticketer.webhook.post(%q, { id = e.entity_id })) end)`, base))
		f.add("x")
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.Greater(t, len(got), 5)
		for len(got) > 0 {
			<-got
		}
		down.Store(false)
		time.Sleep(time.Hour)
		synctest.Wait()
		require.Len(t, got, 1)
		assert.JSONEq(t, `{"id":"WEB-002"}`, (<-got).body)
		assert.Equal(t, scripting.StateRunning, f.status("a").State)
	})
}
