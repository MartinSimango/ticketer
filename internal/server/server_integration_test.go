//go:build integration

package server_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/server"
)

// start runs a server and returns its address, and stop, which shuts it down
// and returns Run's error and how long that took.
func start(t *testing.T, h http.Handler) (addr string, stop func() (error, time.Duration)) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())
	addr = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- server.New(h, config.Config{Port: port}).Run(ctx) }()
	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", addr)
		if err == nil {
			c.Close()
		}
		return err == nil
	}, 5*time.Second, 5*time.Millisecond)
	return addr, func() (error, time.Duration) {
		began := time.Now()
		cancel()
		return <-done, time.Since(began)
	}
}

// Browsers open connections ahead of need. net/http would wait 5 seconds for
// a request on them.
func TestRun_StopsPromptlyWithUnusedConnections(t *testing.T) {
	addr, stop := start(t, http.NotFoundHandler())
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	defer c.Close()
	time.Sleep(50 * time.Millisecond) // let the server accept it

	err, took := stop()
	assert.NoError(t, err)
	assert.Less(t, took, 2*time.Second)
}

func TestRun_LetsRequestsInProgressFinish(t *testing.T) {
	entered := make(chan struct{})
	addr, stop := start(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, "finished")
	}))
	body := make(chan string, 1)
	go func() {
		res, err := http.Get("http://" + addr)
		if !assert.NoError(t, err) {
			body <- ""
			return
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		body <- string(b)
	}()
	<-entered
	err, _ := stop()
	assert.NoError(t, err)
	assert.Equal(t, "finished", <-body)
}

// send makes a request to the server at addr. header holds name, value pairs;
// Host sets the request's host.
func send(t *testing.T, method, addr, body string, header ...string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, "http://"+addr+"/", strings.NewReader(body))
	require.NoError(t, err)
	for i := 0; i < len(header); i += 2 {
		if header[i] == "Host" {
			req.Host = header[i+1]
			continue
		}
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestRun_ProtectsTheRoutes(t *testing.T) {
	addr, stop := start(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer stop()
	const json = "application/json"
	for name, tc := range map[string]struct {
		body   string
		header []string
		status int
	}{
		"plain request":  {"{}", []string{"Content-Type", json}, 200},
		"same origin":    {"{}", []string{"Content-Type", json, "Origin", "http://" + addr}, 200},
		"foreign host":   {"", []string{"Host", "evil.test"}, 403},
		"foreign origin": {"{}", []string{"Content-Type", json, "Origin", "http://evil.test"}, 403},
		"not JSON":       {"{}", []string{"Content-Type", "text/plain"}, 415},
		"too large":      {strings.Repeat(" ", 5<<20+1), []string{"Content-Type", json}, 413},
		"at the limit":   {strings.Repeat(" ", 5<<20), []string{"Content-Type", json}, 200},
	} {
		t.Run(name, func(t *testing.T) {
			res := send(t, "POST", addr, tc.body, tc.header...)
			assert.Equal(t, tc.status, res.StatusCode)
			assert.NotEmpty(t, res.Header.Get("X-Request-Id"))
		})
	}
}

// Event streams need every write to reach the client at once.
func TestRun_DoesNotBufferResponses(t *testing.T) {
	release := make(chan struct{})
	addr, stop := start(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first")
		assert.NoError(t, http.NewResponseController(w).Flush())
		<-release
	}))
	defer stop()
	defer close(release)
	res := send(t, "GET", addr, "")
	got := make([]byte, 5)
	_, err := io.ReadFull(res.Body, got)
	require.NoError(t, err)
	assert.Equal(t, "first", string(got))
}
