//go:build integration

package server_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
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
