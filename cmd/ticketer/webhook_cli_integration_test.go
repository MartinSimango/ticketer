//go:build integration

package main_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLI_Webhooks(t *testing.T) {
	type request struct {
		event, signed, auth string
	}
	var secret atomic.Value // what the receiver checks signatures with
	secret.Store("")
	var status atomic.Int32
	status.Store(204)
	got := make(chan request, 10)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		signed := "no"
		if s := r.Header.Get("X-Ticketer-Signature"); s != "" {
			mac := hmac.New(sha256.New, []byte(secret.Load().(string)))
			_, _ = io.WriteString(mac, r.Header.Get("X-Ticketer-Timestamp")+"."+string(body))
			signed = "wrong"
			if s == "sha256="+hex.EncodeToString(mac.Sum(nil)) {
				signed = "yes"
			}
		}
		got <- request{r.Header.Get("X-Ticketer-Event"), signed, r.Header.Get("Authorization")}
		w.WriteHeader(int(status.Load()))
		if status.Load() != 204 {
			_, _ = io.WriteString(w, "boom \x1b[2J\u009b1m\nsecond line")
		}
	}))
	defer receiver.Close()
	receive := func() request {
		t.Helper()
		select {
		case r := <-got:
			return r
		case <-time.After(10 * time.Second):
			t.Fatal("nothing was sent")
			return request{}
		}
	}

	i := running(t)
	i.ok("project", "create", "WEB", "Web")
	_, _, errs := i.cli("", "webhook", "list")
	assert.Equal(t, "No webhooks\n", errs)

	t.Setenv("HOOK_AUTH", "Bearer tok-1")
	code, out, errs := i.cli("", "webhook", "create", receiver.URL, "--event", "ticket.moved,ticket.created",
		"--project", "web", "--to-column", "done", "--generate-secret", "--header-env", "Authorization=HOOK_AUTH")
	require.Zero(t, code, errs)
	assert.Equal(t, "Created webhook 1, with a secret: "+receiver.URL+"\n", out)
	secret.Store(regexp.MustCompile("Secret: (.*)\n").FindStringSubmatch(errs)[1])
	assert.Equal(t, "Created webhook 2, without a secret: "+receiver.URL+"/2\n",
		i.ok("webhook", "create", receiver.URL+"/2", "--event", "*", "--enabled=false"))

	assert.Regexp(t, `^ID +ENABLED +SECRET +PROJECT +EVENTS +URL
1 +yes +yes +WEB +ticket.moved,ticket.created +http://.*
2 +no +no +all +\* +http://.*/2\n$`, i.ok("webhook", "list"))
	shown := i.ok("webhook", "show", "1")
	assert.Regexp(t, `Secret: +set, so requests are signed\nHeaders: +Authorization\nRetries: +8\n`, shown)
	assert.Contains(t, i.ok("webhook", "show", "2"), "not set, so requests are not signed")
	assert.NotContains(t, shown+i.ok("webhook", "show", "1", "--json"), "tok-1")

	assert.Regexp(t, `^Status: +succeeded\nHTTP status: +204\nTook: +\d+ ms\n$`, i.ok("webhook", "test", "1"))
	assert.Equal(t, request{"webhook.test", "yes", "Bearer tok-1"}, receive())

	// A receiver that fails, and tries to mislead the reader.
	status.Store(400)
	code, out, errs = i.cli("", "webhook", "test", "1")
	assert.Equal(t, 1, code)
	assert.Regexp(t, `^Status: +failed\nHTTP status: +400\nError: +the receiver answered 400.*\nTook: +\d+ ms\n\nboom \[2J1m\nsecond line\n$`, out)
	assert.Contains(t, errs, "ticketer: the test failed: the receiver answered 400")
	receive()
	var one object
	code, out, errs = i.cli("", "webhook", "test", "1", "--json")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, `"status":"failed"`)
	assert.Contains(t, errs, `{"code":"error","message":"the test failed: `)
	receive()

	i.ok("ticket", "create", "WEB", "One")
	assert.Equal(t, "ticket.created", receive().event)
	var list []object
	require.Eventually(t, func() bool {
		i.json(&list, "webhook", "deliveries", "1", "--status", "failed", "--limit", "1")
		return len(list) == 1 && list[0]["event_type"] == "ticket.created"
	}, 10*time.Second, 20*time.Millisecond)
	assert.Equal(t, i.api("/webhooks/1/deliveries"), i.json(&list, "webhook", "deliveries", "1"))
	id := list[0]["id"].(string)
	table := i.ok("webhook", "deliveries", "1")
	assert.Equal(t, 1+len(list), strings.Count(table, "\n"), "one line each: %s", table)
	assert.Regexp(t, `\n`+id+` .* ticket\.created +\d+ +event +failed +1 +400 +the receiver answered 400.*: boom \[2J1m second line\n`, table)
	assert.NotContains(t, table, "\x1b")

	status.Store(204)
	assert.Regexp(t, `^Sending it again as delivery \d+\n$`, i.ok("webhook", "redeliver", "1", id))
	assert.Equal(t, request{"ticket.created", "yes", "Bearer tok-1"}, receive())
	code, _, errs = i.cli("", "webhook", "redeliver", "1", "999")
	assert.Equal(t, 3, code, errs)

	// Other headers stay when one changes.
	code, out, errs = i.cli("X-Two: 2\n", "webhook", "update", "1", "--header-file", "-", "--no-secret", "--json")
	require.Zero(t, code, errs)
	assert.Equal(t, i.api("/webhooks/1"), out)
	assert.Contains(t, out, `"header_names":["Authorization","X-Two"]`)
	i.ok("webhook", "update", "1", "--remove-header", "authorization")
	i.ok("webhook", "test", "1")
	assert.Equal(t, request{"webhook.test", "no", ""}, receive())
	secret.Store("piped")
	code, _, errs = i.cli("piped\n", "webhook", "update", "1", "--secret-file", "-")
	require.Zero(t, code, errs)
	i.ok("webhook", "test", "1")
	assert.Equal(t, "yes", receive().signed)

	code, out, _ = i.cli("", "__complete", "webhook", "show", "")
	assert.Zero(t, code)
	assert.Contains(t, out, "1\t"+receiver.URL)
	last := i.api("/webhooks/1")
	assert.Equal(t, last, i.json(&one, "webhook", "delete", "1", "--yes"))
	assert.Equal(t, "Deleted webhook 2: "+receiver.URL+"/2\n", i.ok("webhook", "delete", "2", "--yes"))
	assert.Equal(t, "[]\n", i.api("/webhooks"))
}
