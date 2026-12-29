//go:build unit || integration

package mcp_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

// stdioClient is a minimal MCP client, with only what other repositories'
// hooks use: one JSON message per line, an answer for each request.
type stdioClient struct {
	t      testing.TB
	in     io.WriteCloser
	out    *bufio.Reader
	nextID int
}

type response struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type toolResult struct {
	Content []struct{ Type, Text string } `json:"content"`
	IsError bool                          `json:"isError"`
}

func newStdioClient(t testing.TB, in io.WriteCloser, out io.Reader) *stdioClient {
	return &stdioClient{t: t, in: in, out: bufio.NewReader(out)}
}

func (c *stdioClient) send(format string, args ...any) {
	c.t.Helper()
	_, err := fmt.Fprintf(c.in, format+"\n", args...)
	require.NoError(c.t, err)
}

func (c *stdioClient) receive() response {
	c.t.Helper()
	line, err := c.out.ReadBytes('\n')
	require.NoError(c.t, err)
	var res response
	require.NoError(c.t, json.Unmarshal(line, &res), "not a protocol message: %s", line)
	return res
}

func (c *stdioClient) request(method string, params any) response {
	c.t.Helper()
	c.nextID++
	raw, err := json.Marshal(params)
	require.NoError(c.t, err)
	c.send(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, c.nextID, method, raw)
	res := c.receive()
	require.Equal(c.t, fmt.Sprint(c.nextID), string(res.ID))
	return res
}

func (c *stdioClient) initialize() {
	c.t.Helper()
	res := c.request("initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test", "version": "1"},
	})
	require.Nil(c.t, res.Error)
	require.Contains(c.t, string(res.Result), `"protocolVersion":"2025-06-18"`)
	c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
}

func (c *stdioClient) call(tool string, args any) toolResult {
	c.t.Helper()
	res := c.request("tools/call", map[string]any{"name": tool, "arguments": args})
	require.Nil(c.t, res.Error)
	var out toolResult
	require.NoError(c.t, json.Unmarshal(res.Result, &out))
	return out
}
