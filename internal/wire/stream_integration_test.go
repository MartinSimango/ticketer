//go:build integration

package wire

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

const streamPath = "/api/v1/events/stream"

// running is the whole daemon in this process, with project WEB.
type running struct {
	*testing.T
	addr     string
	projects *service.ProjectService
	tickets  *service.TicketService
	// stop shuts it down and returns how long that took.
	stop func() time.Duration
}

func start(t *testing.T) *running {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())

	store := testsupport.NewStore(t)
	app := Wire(config.Config{Port: port, EventRetentionDays: 1}, store, daemon.Instance{})
	ctx, cancel := context.WithCancel(t.Context())
	require.NoError(t, app.Events.Start(ctx))
	done := make(chan error, 1)
	go func() { done <- app.Server.Run(ctx) }()
	r := &running{T: t, addr: l.Addr().String(), projects: service.NewProjectService(store), tickets: service.NewTicketService(store)}
	stopped := false
	r.stop = func() time.Duration {
		if stopped {
			return 0
		}
		stopped = true
		began := time.Now()
		cancel()
		assert.NoError(t, <-done)
		app.Events.Stop()
		return time.Since(began)
	}
	t.Cleanup(func() { r.stop() })
	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", r.addr)
		if err == nil {
			c.Close()
		}
		return err == nil
	}, 5*time.Second, 5*time.Millisecond)
	_, err = r.projects.Create(t.Context(), api.ProjectCreate{Key: "WEB", Name: "Web"})
	require.NoError(t, err)
	return r
}

func (r *running) ticket(project, description string) {
	r.Helper()
	_, err := r.tickets.Create(r.Context(), api.TicketCreate{Project: project, Title: "x", Description: &description})
	assert.NoError(r, err)
}

type client struct {
	*testing.T
	res *http.Response
	in  *bufio.Reader
}

// connect opens a stream. header holds name, value pairs.
func (r *running) connect(query string, header ...string) *client {
	r.Helper()
	req, err := http.NewRequest("GET", "http://"+r.addr+streamPath+query, nil)
	require.NoError(r, err)
	for i := 0; i < len(header); i += 2 {
		if header[i] == "Host" {
			req.Host = header[i+1]
		}
		req.Header.Set(header[i], header[i+1])
	}
	hc := &http.Client{Transport: &http.Transport{}}
	res, err := hc.Do(req)
	require.NoError(r, err)
	r.Cleanup(func() { res.Body.Close(); hc.CloseIdleConnections() })
	return &client{r.T, res, bufio.NewReader(res.Body)}
}

// next returns the next block with an id, as "event id". It is "end" when the
// stream has ended properly.
func (c *client) next() string {
	c.Helper()
	fields := map[string]string{}
	for {
		line, err := c.in.ReadString('\n')
		if err == io.EOF {
			return "end"
		}
		require.NoError(c, err)
		if line == "\n" {
			if fields["id"] != "" {
				break
			}
			continue
		}
		name, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), ": ")
		fields[name] = value
	}
	if fields["event"] != "" {
		return fields["event"] + " " + fields["id"]
	}
	var e api.Event
	require.NoError(c, json.Unmarshal([]byte(fields["data"]), &e))
	assert.Equal(c, fields["id"], e.Id)
	return string(e.Type) + " " + e.Id
}

func TestStream_ReceivesFiltersAndResumes(t *testing.T) {
	r := start(t)
	all, web := r.connect(""), r.connect("?project=web")
	assert.Equal(t, "text/event-stream", all.res.Header.Get("Content-Type"))
	assert.Equal(t, "reset 1", all.next())
	assert.Equal(t, "reset 1", web.next())
	_, err := r.projects.Create(t.Context(), api.ProjectCreate{Key: "API", Name: "API"})
	require.NoError(t, err)
	r.ticket("WEB", "")
	assert.Equal(t, "project.created 2", all.next())
	assert.Equal(t, "ticket.created 3", all.next())
	assert.Equal(t, "ticket.created 3", web.next())

	all.res.Body.Close()
	r.ticket("API", "")
	r.ticket("WEB", "")
	again := r.connect("", "Last-Event-ID", "3")
	assert.Equal(t, "ticket.created 4", again.next())
	assert.Equal(t, "ticket.created 5", again.next())
	assert.Equal(t, "ticket.created 5", r.connect("?project=WEB", "Last-Event-ID", "3").next())
	assert.Equal(t, "ticket.created 5", web.next())
	r.ticket("WEB", "")
	assert.Equal(t, "ticket.created 6", again.next())

	for _, id := range []string{"99", "nonsense", "a,b", ""} {
		assert.Equal(t, "reset 6", r.connect("", "Last-Event-ID", id).next(), "%q", id)
	}
}

func TestStream_IsProtected(t *testing.T) {
	r := start(t)
	for _, header := range [][]string{
		{"Host", "evil.test"},
		{"Origin", "http://evil.test"},
		{"Origin", "null"},
	} {
		res := r.connect("", header...).res
		assert.Equal(t, http.StatusForbidden, res.StatusCode, header)
		assert.Equal(t, "application/json", res.Header.Get("Content-Type"))
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), `"code":"forbidden"`)
	}
	assert.Equal(t, "reset 1", r.connect("", "Origin", "http://"+r.addr).next())
}

func TestStream_RefusesTooMany(t *testing.T) {
	r := start(t)
	for range service.MaxEventStreams {
		assert.Equal(t, http.StatusOK, r.connect("").res.StatusCode)
	}
	res := r.connect("").res
	assert.Equal(t, http.StatusServiceUnavailable, res.StatusCode)
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"code":"unavailable"`)
}

func TestStream_LeavesNothingBehind(t *testing.T) {
	r := start(t)
	r.connect("").next()
	time.Sleep(100 * time.Millisecond) // for what else is starting
	before := runtime.NumGoroutine()
	var clients []*client
	for range 30 {
		clients = append(clients, r.connect(""))
	}
	assert.GreaterOrEqual(t, runtime.NumGoroutine(), before+30)
	r.ticket("WEB", "")
	for _, c := range clients {
		assert.Equal(t, "reset 1", c.next())
		c.res.Body.Close()
	}
	// Eventually and the database pool have a few of their own.
	assert.Eventually(t, func() bool { return runtime.NumGoroutine() <= before+5 }, 10*time.Second, 20*time.Millisecond)
}

// stalled connects a client that never reads.
func (r *running) stalled() net.Conn {
	r.Helper()
	c, err := net.Dial("tcp", r.addr)
	require.NoError(r, err)
	r.Cleanup(func() { c.Close() })
	_, err = fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\n\r\n", streamPath, r.addr)
	require.NoError(r, err)
	time.Sleep(100 * time.Millisecond) // until it is subscribed
	return c
}

// flood makes more events than the connection's buffers hold.
func (r *running) flood() {
	r.Helper()
	for range 20 {
		r.ticket("WEB", strings.Repeat("x", 1<<20))
	}
}

func TestStream_DropsAClientThatStopsReading(t *testing.T) {
	r := start(t)
	slow, quick := r.stalled(), r.connect("")
	quick.next()
	// At the same time, or the quick one would have stopped reading too.
	flooded := make(chan struct{})
	go func() {
		defer close(flooded)
		r.flood()
	}()
	for i := range 20 {
		assert.Equal(t, fmt.Sprintf("ticket.created %d", i+2), quick.next(), "it holds up nobody else")
	}
	<-flooded
	time.Sleep(2 * time.Second)
	_ = slow.SetReadDeadline(time.Now().Add(10 * time.Second))
	n, err := io.Copy(io.Discard, slow)
	assert.False(t, errors.Is(err, os.ErrDeadlineExceeded), "the daemon should have ended the connection")
	assert.Less(t, n, int64(20<<20))
}

func TestStream_EndsWhenTheDaemonStops(t *testing.T) {
	t.Run("clients that read", func(t *testing.T) {
		r := start(t)
		a, b := r.connect(""), r.connect("")
		a.next()
		b.next()
		assert.Less(t, r.stop(), 3*time.Second)
		assert.Equal(t, "end", a.next())
		assert.Equal(t, "end", b.next())
	})
	t.Run("a client that doesn't read", func(t *testing.T) {
		r := start(t)
		r.stalled()
		r.flood()
		assert.Less(t, r.stop(), 4*time.Second)
	})
}
