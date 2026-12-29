//go:build unit

package mcp_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/mcp"
)

// flaky is a daemon whose next requests can go wrong.
type flaky struct {
	*httptest.Server
	received atomic.Int32
	// cut makes that many requests lose their connection after they were
	// carried out.
	cut atomic.Int32
}

func newFlaky(t *testing.T, svc mcp.Services) *flaky {
	f := &flaky{}
	h := mcp.NewHandler(svc, "v0.0.0-test")
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.received.Add(1)
		if f.cut.Add(-1) >= 0 {
			h.ServeHTTP(httptest.NewRecorder(), r)
			panic(http.ErrAbortHandler)
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func TestBridge_SurvivesARestart(t *testing.T) {
	svc := newServices(t)
	first, second := newFlaky(t, svc), newFlaky(t, svc)
	daemons := []string{first.URL, second.URL}
	c := startBridge(t, func(context.Context) (string, error) {
		url := daemons[0]
		daemons = daemons[1:]
		return url, nil
	})
	c.initialize()
	first.Close()
	// The request never arrived, so even a change is made again.
	assert.False(t, c.call("create_project", args{"key": "WEB", "name": "Web"}).IsError)
	assert.EqualValues(t, 1, second.received.Load())
}

func TestBridge_NeverRepeatsAChange(t *testing.T) {
	f := newFlaky(t, newServices(t))
	c := startBridge(t, at(f.URL))
	c.initialize()

	before := f.received.Load()
	f.cut.Store(1)
	res := c.request("tools/call", args{"name": "create_project", "arguments": args{"key": "WEB", "name": "Web"}})
	require.NotNil(t, res.Error)
	assert.Contains(t, res.Error.Message, "may or may not have been made")
	assert.EqualValues(t, 1, f.received.Load()-before)

	// Reading is repeated.
	f.cut.Store(1)
	assert.Contains(t, c.call("list_projects", args{}).text(t), `"key": "WEB"`)
	f.cut.Store(1)
	assert.Nil(t, c.request("tools/list", args{}).Error)

	// But not forever.
	f.cut.Store(100)
	before = f.received.Load()
	res = c.request("tools/list", args{})
	require.NotNil(t, res.Error)
	assert.Contains(t, res.Error.Message, "can't reach the Ticketer daemon")
	assert.EqualValues(t, 3, f.received.Load()-before)

	f.cut.Store(0)
	assert.False(t, c.call("list_projects", args{}).IsError, "the bridge carries on")
}

func TestBridge_WithoutADaemon(t *testing.T) {
	srv := newServer(t, newServices(t))
	running := false
	c := startBridge(t, func(context.Context) (string, error) {
		if !running {
			return "", errors.New("the daemon doesn't start")
		}
		return srv.URL, nil
	})
	res := c.request("initialize", args{"protocolVersion": "2025-06-18"})
	require.NotNil(t, res.Error)
	assert.Equal(t, "the daemon doesn't start", res.Error.Message)
	running = true
	c.initialize()
}

func TestBridge_AnswersBadMessages(t *testing.T) {
	c := startBridge(t, at(newServer(t, newServices(t)).URL))
	c.send(`{"jsonrpc":`)
	res := c.receive()
	assert.Equal(t, "null", string(res.ID))
	assert.Equal(t, -32700, res.Error.Code)
	c.send(`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`)
	assert.Equal(t, -32600, c.receive().Error.Code)
	c.send(``)
	c.send(`{"jsonrpc":"2.0","id":7,"result":{}}`) // answers nothing the daemon asked
	c.initialize()
	assert.NotNil(t, c.request("nope", args{}).Error)
	assert.Equal(t, -32602, c.request("tools/call", args{"name": "nope"}).Error.Code)
}

func TestBridge_ReportsOtherAnswers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = io.WriteString(w, `{"code":"payload_too_large","message":"request body is larger than 5 MiB"}`)
	}))
	defer srv.Close()
	c := startBridge(t, at(srv.URL))
	res := c.request("tools/call", args{"name": "create_ticket"})
	require.NotNil(t, res.Error)
	assert.Contains(t, res.Error.Message, "request body is larger than 5 MiB")
}

// A client may close the input as soon as it has sent its last request.
func TestBridge_AnswersEverythingBeforeItQuits(t *testing.T) {
	srv := newServer(t, newServices(t))
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_project","arguments":{"key":"WEB","name":"Web"}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"create_ticket","arguments":{"project":"WEB","title":"One"}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_ticket","arguments":{"id":"WEB-001"}}}`
	var out bytes.Buffer
	bridge := mcp.Bridge{Daemon: at(srv.URL)}
	require.NoError(t, bridge.Run(t.Context(), strings.NewReader(in), &out))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 3)
	assert.Contains(t, lines[2], `"id":3`, "answers come in order")
	assert.Contains(t, lines[2], `WEB-001`)
	assert.NotContains(t, out.String(), "isError")
}

func TestBridge_QuitsWhenTheDaemonHangs(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	bridge := mcp.Bridge{Daemon: at(srv.URL)}
	began := time.Now()
	require.NoError(t, bridge.Run(t.Context(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), io.Discard))
	assert.Less(t, time.Since(began), 4*time.Second)
}

// The SDK's client speaks the newest version of the protocol, without an
// initialize and with its extra headers.
func TestBridge_NewestProtocol(t *testing.T) {
	inReader, in := io.Pipe()
	out, outWriter := io.Pipe()
	bridge := mcp.Bridge{Daemon: at(newServer(t, newServices(t)).URL)}
	go func() { _ = bridge.Run(context.Background(), inReader, outWriter) }()
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, &sdk.ClientOptions{
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) {},
	})
	session, err := client.Connect(t.Context(), &sdk.IOTransport{Reader: out, Writer: in}, nil)
	require.NoError(t, err)
	defer session.Close()
	assert.Equal(t, "2026-07-28", session.InitializeResult().ProtocolVersion)
	res, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: "create_project", Arguments: args{"key": "WEB", "name": "Wéb"}})
	require.NoError(t, err)
	assert.False(t, res.IsError)
	_, err = session.CallTool(t.Context(), &sdk.CallToolParams{Name: " ünknown"})
	assert.ErrorContains(t, err, "unknown tool")
}
