//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// TestServe_Webhooks stops the daemon while a receiver keeps it waiting, and
// starts it again with the receiver working.
func TestServe_Webhooks(t *testing.T) {
	const secret, token = "hush-hush", "tok-12345678"
	var working atomic.Bool
	type delivery struct{ id, event, body string }
	got := make(chan delivery, 10)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- delivery{r.Header.Get("X-Ticketer-Delivery"), r.Header.Get("X-Ticketer-Event"), string(body)}
		if !working.Load() {
			<-r.Context().Done()
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, "%s %s", r.Header.Get("Authorization"), secret)
	}))
	defer receiver.Close()
	receive := func() delivery {
		t.Helper()
		select {
		case d := <-got:
			return d
		case <-time.After(10 * time.Second):
			t.Fatal("nothing was delivered")
			return delivery{}
		}
	}

	dir := t.TempDir()
	var responses strings.Builder
	serve := func(use func(call func(method, path, body string, status int) string)) {
		port := freePort(t)
		base := fmt.Sprintf("http://127.0.0.1:%d", port)
		cmd, out := command(t, port, "serve")
		cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+dir, "TICKETER_LOG_LEVEL=debug")
		require.NoError(t, cmd.Start())
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		require.Eventually(t, func() bool {
			res, err := http.Get(base + "/health")
			if err == nil {
				res.Body.Close()
			}
			return err == nil
		}, 10*time.Second, 20*time.Millisecond)
		use(func(method, path, body string, status int) string {
			t.Helper()
			req, err := http.NewRequest(method, base+"/api/v1"+path, strings.NewReader(body))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			res, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer res.Body.Close()
			b, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			require.Equal(t, status, res.StatusCode, "%s", b)
			responses.Write(b)
			return string(b)
		})
		began := time.Now()
		require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
		require.NoError(t, cmd.Wait(), "output:\n%s", out)
		assert.Less(t, time.Since(began), 3*time.Second, "stopping doesn't wait for receivers")
	}

	var first delivery
	serve(func(call func(method, path, body string, status int) string) {
		call("POST", "/projects", `{"key":"WEB","name":"Web"}`, 201)
		call("POST", "/webhooks", `{"url":"`+receiver.URL+`/url-token","event_types":["ticket.created"],
			"secret":"`+secret+`","headers":{"Authorization":"Bearer `+token+`"}}`, 201)
		call("POST", "/tickets", `{"project":"WEB","title":"ticket-title"}`, 201)
		first = receive()
		assert.Equal(t, "ticket.created", first.event)
		var events, body []any
		require.NoError(t, json.Unmarshal([]byte(call("GET", "/events?type=ticket.created", "", 200)), &events))
		require.NoError(t, json.Unmarshal([]byte("["+first.body+"]"), &body))
		assert.Equal(t, events, body, "the payload is the event as the API shows it")
		call("GET", "/webhooks/1/deliveries", "", 200)
	})

	working.Store(true)
	serve(func(call func(method, path, body string, status int) string) {
		assert.Equal(t, first, receive(), "the same delivery, sent again")
		var log []api.WebhookDelivery
		require.Eventually(t, func() bool {
			require.NoError(t, json.Unmarshal([]byte(call("GET", "/webhooks/1/deliveries", "", 200)), &log))
			return log[0].Status == api.DeliveryFailed
		}, 10*time.Second, 20*time.Millisecond)
		assert.Equal(t, "[redacted] [redacted]", *log[0].ResponseBody)
		assert.Equal(t, 400, *log[0].StatusCode)
		call("POST", "/webhooks/1/test", "", 200)
		assert.Equal(t, "webhook.test", receive().event)
		call("POST", "/webhooks/1/deliveries/1/redeliver", "", 202)
		assert.Equal(t, first.body, receive().body)
		call("PATCH", "/webhooks/1", `{"secret":"`+secret+`"}`, 200)
		call("GET", "/webhooks", "", 200)
	})

	logs, err := os.ReadFile(filepath.Join(dir, "logs", "ticketer.log"))
	require.NoError(t, err)
	assert.Contains(t, string(logs), "webhook not delivered")
	for _, private := range []string{secret, token} {
		assert.NotContains(t, string(logs), private)
		assert.NotContains(t, responses.String(), private)
	}
	assert.NotContains(t, string(logs), "url-token")
	assert.NotContains(t, string(logs), "ticket-title")
}
