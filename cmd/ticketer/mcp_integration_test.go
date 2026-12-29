//go:build integration

package main_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testDaemon is a `ticketer serve` that a test can stop and start again.
type testDaemon struct {
	t    *testing.T
	port int
	dir  string
	cmd  *exec.Cmd
	out  *bytes.Buffer
}

func newTestDaemon(t *testing.T) *testDaemon {
	d := &testDaemon{t: t, port: freePort(t), dir: t.TempDir()}
	d.start()
	t.Cleanup(func() { _ = d.cmd.Process.Kill() })
	return d
}

func (d *testDaemon) url() string { return fmt.Sprintf("http://127.0.0.1:%d", d.port) }

func (d *testDaemon) start() {
	d.t.Helper()
	d.cmd, d.out = command(d.t, d.port, "serve")
	d.cmd.Env = append(d.cmd.Env, "TICKETER_DATA_DIR="+d.dir)
	require.NoError(d.t, d.cmd.Start())
	require.Eventually(d.t, func() bool {
		res, err := http.Get(d.url() + "/health")
		if err == nil {
			res.Body.Close()
		}
		return err == nil
	}, 10*time.Second, 20*time.Millisecond)
}

// stop stops the daemon as a user would, and checks that it is quick about it.
func (d *testDaemon) stop() {
	d.t.Helper()
	began := time.Now()
	require.NoError(d.t, d.cmd.Process.Signal(syscall.SIGTERM))
	require.NoError(d.t, d.cmd.Wait(), "output:\n%s", d.out)
	assert.Less(d.t, time.Since(began), 2*time.Second)
}

// bridge returns the command `ticketer mcp` for this daemon.
func (d *testDaemon) bridge() *exec.Cmd {
	cmd, _ := command(d.t, d.port, "mcp")
	cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+d.dir)
	cmd.Stdout, cmd.Stderr = nil, nil
	return cmd
}

func (d *testDaemon) connect(t *testing.T, transport sdk.Transport) *sdk.ClientSession {
	t.Helper()
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), transport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// overHTTP and overStdio connect a client with each transport.
func (d *testDaemon) overHTTP(t *testing.T) *sdk.ClientSession {
	return d.connect(t, &sdk.StreamableClientTransport{Endpoint: d.url() + "/mcp"})
}

func (d *testDaemon) overStdio(t *testing.T) *sdk.ClientSession {
	return d.connect(t, &sdk.CommandTransport{Command: d.bridge()})
}

func callTool(t *testing.T, s *sdk.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	res, err := s.CallTool(context.WithoutCancel(t.Context()), &sdk.CallToolParams{Name: tool, Arguments: args})
	if !assert.NoError(t, err) {
		return ""
	}
	text := res.Content[0].(*sdk.TextContent).Text
	assert.False(t, res.IsError, text)
	return text
}

func TestMCP_ClientsShareTheData(t *testing.T) {
	d := newTestDaemon(t)
	clients := map[string]*sdk.ClientSession{
		"http 1": d.overHTTP(t), "http 2": d.overHTTP(t), "stdio 1": d.overStdio(t), "stdio 2": d.overStdio(t),
	}
	callTool(t, clients["stdio 1"], "create_project", map[string]any{"key": "WEB", "name": "Web"})

	const each = 10
	var wg sync.WaitGroup
	for name, c := range clients {
		wg.Go(func() {
			for i := range each {
				callTool(t, c, "create_ticket", map[string]any{"project": "WEB", "title": fmt.Sprintf("%s %d", name, i)})
			}
		})
	}
	wg.Wait()

	var before string
	for name, c := range clients {
		list := callTool(t, c, "list_tickets", map[string]any{"project": "WEB"})
		assert.Equal(t, each*len(clients), strings.Count(list, `"id"`), name)
		if before != "" {
			assert.Equal(t, before, list, name)
		}
		before = list
	}
	d.stop()
	assert.Contains(t, d.out.String(), `"route":"/mcp"`)
	assert.NotContains(t, d.out.String(), "stdio 1", "ticket contents stay out of the log")
}

func TestMCP_ClientsSurviveARestart(t *testing.T) {
	d := newTestDaemon(t)
	clients := []*sdk.ClientSession{d.overStdio(t), d.overHTTP(t)}
	callTool(t, clients[0], "create_project", map[string]any{"key": "WEB", "name": "Web"})
	d.stop()
	d.start()
	for i, c := range clients {
		assert.Contains(t, callTool(t, c, "create_ticket", map[string]any{"project": "WEB", "title": "After"}), fmt.Sprintf("WEB-%03d", i+1))
	}
	d.stop()
}

// Not even a client that asks on a stream may hold up the shutdown.
func TestMCP_OpenConnectionsDontDelayTheShutdown(t *testing.T) {
	d := newTestDaemon(t)
	d.overHTTP(t)
	d.overStdio(t)
	for _, version := range []string{"2025-06-18", "2025-11-25", "2026-07-28"} {
		req, err := http.NewRequest("GET", d.url()+"/mcp", nil)
		require.NoError(t, err)
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Mcp-Protocol-Version", version)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
	}
	d.stop()
}

func TestMCP_IsProtectedLikeTheAPI(t *testing.T) {
	d := newTestDaemon(t)
	for name, tc := range map[string]struct {
		header, value string
		status        int
	}{
		"a web page":    {"Origin", "http://evil.test", http.StatusForbidden},
		"another host":  {"Host", "evil.test", http.StatusForbidden},
		"not JSON":      {"Content-Type", "text/plain", http.StatusUnsupportedMediaType},
		"a real client": {"X-Test", "1", http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			req, err := http.NewRequest("POST", d.url()+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set(tc.header, tc.value)
			if tc.header == "Host" {
				req.Host = tc.value
			}
			res, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer res.Body.Close()
			assert.Equal(t, tc.status, res.StatusCode)
		})
	}
}

// Hooks of other repositories use the MCP server like this: a handshake with
// a fixed version, some calls whose first text they parse, and a kill.
func TestMCP_HookProtocol(t *testing.T) {
	d := newTestDaemon(t)
	s := d.overHTTP(t)
	callTool(t, s, "create_project", map[string]any{"key": "WEB", "name": "Web"})
	callTool(t, s, "create_ticket", map[string]any{"project": "WEB", "title": "Merged"})

	cmd := d.bridge()
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	lines := bufio.NewScanner(out)
	id := 0
	request := func(method, params string) json.RawMessage {
		id++
		_, err := fmt.Fprintf(in, `{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`+"\n", id, method, params)
		require.NoError(t, err)
		require.True(t, lines.Scan())
		var msg struct {
			ID     int
			Result json.RawMessage
			Error  any
		}
		require.NoError(t, json.Unmarshal(lines.Bytes(), &msg), "every line is a message: %s", lines.Text())
		require.Equal(t, id, msg.ID)
		require.Nil(t, msg.Error)
		return msg.Result
	}
	tool := func(name, args string) map[string]any {
		var res struct{ Content []struct{ Text string } }
		require.NoError(t, json.Unmarshal(request("tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args)), &res))
		var out map[string]any
		require.NoError(t, json.Unmarshal([]byte(res.Content[0].Text), &out))
		return out
	}

	request("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"hook","version":"1"}}`)
	_, err = io.WriteString(in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	require.NoError(t, err)
	assert.Equal(t, "backlog", tool("get_ticket", `{"id":"WEB-001"}`)["status"])
	assert.Equal(t, "done", tool("update_ticket", `{"id":"WEB-001","status":"done"}`)["status"])
	assert.Equal(t, "Ticket not found: WEB-404", tool("get_ticket", `{"id":"WEB-404"}`)["error"])
	assert.Contains(t, callTool(t, s, "get_ticket", map[string]any{"id": "WEB-001"}), `"status": "done"`)

	began := time.Now()
	require.NoError(t, in.Close())
	assert.False(t, lines.Scan())
	assert.NoError(t, cmd.Wait(), "it quits by itself when its input closes")
	assert.Less(t, time.Since(began), time.Second)
}

// pipe runs `ticketer mcp` with everything it should answer as its input.
func pipe(t *testing.T, dir string, port int, input string) (stdout, stderr string) {
	t.Helper()
	cmd, _ := command(t, port, "mcp")
	cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+dir)
	var out, errs bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(input), &out, &errs
	require.NoError(t, cmd.Run(), errs.String())
	return out.String(), errs.String()
}

const listProjects = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_projects"}}` + "\n"

func TestMCP_StartsTheDaemon(t *testing.T) {
	i := newInstance(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			out, _ := pipe(t, i.dir, i.port, listProjects)
			assert.Equal(t, `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"[]"}]}}`+"\n", out)
		})
	}
	wg.Wait()
	assert.Contains(t, i.must("daemon", "stop"), "Stopped", "it outlives the clients that started it")
}

func TestMCP_BigRequests(t *testing.T) {
	d := newTestDaemon(t)
	create := func(size int) string {
		out, _ := pipe(t, d.dir, d.port, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_ticket",`+
			`"arguments":{"project":"NOPE","title":"x","description":"`+strings.Repeat("a", size)+`"}}}`)
		return out
	}
	assert.Contains(t, create(4<<20), "Project not found: NOPE")
	for range 5 {
		assert.Contains(t, create(6<<20), "refused the request: request body is larger than 5 MiB")
	}
}

func TestMCP_SaysWhyTheDaemonDoesntStart(t *testing.T) {
	i := newInstance(t)
	require.NoError(t, os.MkdirAll(filepath.Join(i.dir, "config"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(i.dir, "config", "settings.json"), []byte("{"), 0o600))
	out, _ := pipe(t, i.dir, i.port, listProjects)
	assert.Contains(t, out, `"error"`)
	assert.Contains(t, out, "settings.json")
}

// After `daemon stop`, only a new request starts the daemon again, at the
// address that it then has.
func TestMCP_FollowsTheDaemonToAnotherPort(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	setPort := func() {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "config"), 0o700))
		settings := fmt.Sprintf(`{"port":%d}`, freePort(t))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "config", "settings.json"), []byte(settings), 0o600))
	}
	ticketer := func(args ...string) *exec.Cmd {
		cmd, _ := command(t, 0, args...)
		cmd.Env = append(cmd.Env, "TICKETER_PORT=", "TICKETER_DATA_DIR="+dir)
		cmd.Stdout, cmd.Stderr = nil, nil
		return cmd
	}
	setPort()
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).
		Connect(t.Context(), &sdk.CommandTransport{Command: ticketer("mcp")}, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = session.Close()
		assert.NoError(t, ticketer("daemon", "stop").Run())
	})
	callTool(t, session, "create_project", map[string]any{"key": "WEB", "name": "Web"})

	require.NoError(t, ticketer("daemon", "stop").Run())
	setPort()
	time.Sleep(200 * time.Millisecond)
	require.Error(t, ticketer("daemon", "status").Run(), "it stays stopped until it is needed")
	assert.Contains(t, callTool(t, session, "create_ticket", map[string]any{"project": "WEB", "title": "One"}), "WEB-001")
}

// The same changes give the same events, whether made over HTTP or MCP.
func TestMCP_GivesTheSameEventsAsHTTP(t *testing.T) {
	type change struct {
		method, path, body string // over HTTP
		tool, args         string // over MCP
	}
	changes := []change{
		{"POST", "/projects", `{"key":"WEB","name":"Web"}`, "create_project", `{"key":"WEB","name":"Web"}`},
		{"POST", "/projects", `{"key":"OLD","name":"Old"}`, "create_project", `{"key":"OLD","name":"Old"}`},
		{"POST", "/projects/WEB/columns", `{"name":"In QA"}`, "create_column", `{"project":"WEB","name":"In QA"}`},
		{"PATCH", "/projects/WEB/columns/in_qa", `{"name":"QA","on_board":false}`, "update_column", `{"project":"WEB","slug":"in_qa","name":"QA","on_board":false}`},
		{"POST", "/tickets", `{"project":"WEB","title":"One","labels":["a","b"],"type":"bug"}`, "create_ticket", `{"project":"WEB","title":"One","labels":["a","b"],"type":"bug"}`},
		{"POST", "/tickets", `{"project":"WEB","title":"Two","status":"in_qa"}`, "create_ticket", `{"project":"WEB","title":"Two","status":"in_qa"}`},
		{"PATCH", "/tickets/WEB-001", `{"title":"First","labels":[],"status":"in_qa"}`, "update_ticket", `{"id":"WEB-001","title":"First","labels":[],"status":"in_qa"}`},
		{"PATCH", "/tickets/WEB-001", `{"title":"First"}`, "update_ticket", `{"id":"WEB-001","title":"First"}`},
		{"POST", "/tickets/WEB-001/move", `{"status":"in_qa","position":0}`, "move_ticket", `{"id":"WEB-001","status":"in_qa","position":0}`},
		{"DELETE", "/tickets/WEB-002", "", "delete_ticket", `{"id":"WEB-002"}`},
		{"DELETE", "/projects/OLD", "", "delete_project", `{"id":"PROJ-2"}`},
	}
	overHTTP, overMCP := newTestDaemon(t), newTestDaemon(t)
	client := overMCP.overStdio(t)
	for _, c := range changes {
		req, err := http.NewRequest(c.method, overHTTP.url()+"/api/v1"+c.path, strings.NewReader(c.body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		res.Body.Close()
		require.Less(t, res.StatusCode, 300, c.path)

		var args map[string]any
		require.NoError(t, json.Unmarshal([]byte(c.args), &args))
		callTool(t, client, c.tool, args)
	}

	events := func(d *testDaemon, origin string) []any {
		_, body := get(t, d.url()+"/api/v1/events")
		var out []any
		require.NoError(t, json.Unmarshal([]byte(body), &out))
		for _, e := range out {
			e := e.(map[string]any)
			assert.Equal(t, origin, e["origin"])
			delete(e, "origin")
			delete(e, "id")
			withoutTimes(e)
		}
		return out
	}
	want := events(overHTTP, "api")
	assert.Len(t, want, 11) // the title and status change gives two, the empty change none
	assert.Equal(t, want, events(overMCP, "mcp"))
}

func withoutTimes(v any) {
	switch v := v.(type) {
	case map[string]any:
		for _, k := range []string{"timestamp", "created_at", "updated_at"} {
			delete(v, k)
		}
		for _, child := range v {
			withoutTimes(child)
		}
	case []any:
		for _, child := range v {
			withoutTimes(child)
		}
	}
}
