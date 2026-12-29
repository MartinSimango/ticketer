//go:build integration

package main_test

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A stream is one request that can last for days.
func TestServe_StopsPromptlyWithOpenStreams(t *testing.T) {
	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	cmd, out := command(t, port, "serve")
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	require.Eventually(t, func() bool {
		res, err := http.Get(base + "/health")
		if err == nil {
			res.Body.Close()
		}
		return err == nil
	}, 10*time.Second, 20*time.Millisecond)

	var streams []*bufio.Reader
	for range 8 {
		res, err := (&http.Client{Transport: &http.Transport{}}).Get(base + "/api/v1/events/stream?project=secret")
		require.NoError(t, err)
		defer res.Body.Close()
		in := bufio.NewReader(res.Body)
		_, err = in.ReadString('\n')
		require.NoError(t, err)
		streams = append(streams, in)
	}

	began := time.Now()
	require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
	for _, in := range streams {
		_, err := io.Copy(io.Discard, in)
		assert.NoError(t, err, "it ends, it isn't cut off")
	}
	require.NoError(t, cmd.Wait(), "output:\n%s", out)
	assert.Less(t, time.Since(began), 4*time.Second)
	assert.Equal(t, 8, strings.Count(out.String(), `"route":"GET /api/v1/events/stream","status":200`), out)
	assert.NotContains(t, out.String(), "secret")
	assert.NotContains(t, out.String(), `"level":"ERROR"`)
}
