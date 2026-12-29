package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
)

const (
	// answerTimeout is ample: the daemon answers in milliseconds, or within
	// 25 s if a plugin takes its time over an action.
	answerTimeout = 30 * time.Second
	// quitTimeout is how long the bridge still works on what it has read when
	// its input closes.
	quitTimeout = 2 * time.Second
	// readAhead is how many messages are read before the first is answered.
	readAhead = 64
	// bigBody is the size from which the daemon is asked whether it takes a
	// request before the body is sent. If it refused one while being sent it,
	// its answer could get lost.
	bigBody = 1 << 20
)

// The JSON-RPC error codes the bridge uses.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeInternal       = -32603
)

// ServeStdio serves MCP over in and out by asking the daemon, which it starts
// when a request needs it. It logs to stderr.
func ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	dir, err := config.DataDir()
	if err != nil {
		return err
	}
	m, err := daemon.New(dir)
	if err != nil {
		return err
	}
	bridge := Bridge{Daemon: func(ctx context.Context) (string, error) {
		d, _, err := m.Start(ctx)
		if err != nil {
			return "", err
		}
		return d.URL, nil
	}}
	return bridge.Run(ctx, in, out)
}

// Bridge is an MCP server over stdio that passes every request on to the
// daemon, one at a time and in order. The daemon keeps no sessions, so the
// bridge survives a restart of it by just asking again.
type Bridge struct {
	// Daemon makes sure that the daemon runs and returns its base URL, e.g.
	// http://127.0.0.1:7331. The first request calls it, and so does each one
	// that can't reach the daemon, since a restart can change the address.
	Daemon func(ctx context.Context) (string, error)

	client  *http.Client
	baseURL string // "" when the daemon must be looked for
	// version is the MCP version that the client's initialize settled on.
	version string
}

// Run answers the messages on in, one per line, until it ends. Only protocol
// messages are written to out.
func (b *Bridge) Run(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	b.client = &http.Client{
		Timeout: answerTimeout,
		// With a connection per request, a request that fails after its
		// connection was made may have arrived, and any other can't have.
		Transport: &http.Transport{DisableKeepAlives: true, ExpectContinueTimeout: 5 * time.Second},
	}

	lines := make(chan []byte, readAhead)
	var readErr error
	go func() {
		defer close(lines)
		r := bufio.NewReader(in)
		for {
			line, err := r.ReadBytes('\n')
			if line = bytes.TrimSpace(line); len(line) > 0 {
				select {
				case lines <- line:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					readErr = err
				}
				time.AfterFunc(quitTimeout, cancel)
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case line, ok := <-lines:
			if !ok {
				return readErr
			}
			for _, answer := range b.answer(ctx, line) {
				if _, err := out.Write(append(answer, '\n')); err != nil {
					return fmt.Errorf("writing an answer: %w", err)
				}
			}
		}
	}
}

// request is what the bridge needs to know of a client's message.
type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// answer returns the messages that answer one from the client, if any.
func (b *Bridge) answer(ctx context.Context, line []byte) [][]byte {
	if !json.Valid(line) {
		return failed(nil, codeParse, "the message isn't valid JSON")
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return failed(nil, codeInvalidRequest, "the message must be a single JSON-RPC request")
	}
	if req.Method == "" || len(req.ID) == 0 || string(req.ID) == "null" {
		return nil // Notifications and responses mean nothing to a daemon without sessions.
	}

	answers, err := b.forward(ctx, req, line)
	if err != nil {
		slog.Error("a request failed", "method", req.Method, "error", err)
		return failed(req.ID, codeInternal, err.Error())
	}
	return answers
}

// failed is a JSON-RPC error response.
func failed(id json.RawMessage, code int, message string) [][]byte {
	type rpcError struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if id == nil {
		id = json.RawMessage("null")
	}
	b, err := json.Marshal(struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   rpcError        `json:"error"`
	}{"2.0", id, rpcError{code, message}})
	if err != nil {
		panic(err) // id is valid JSON
	}
	return [][]byte{b}
}

// forward sends a request to the daemon and returns its answer. If the daemon
// is gone, it is brought back and asked again, unless that could repeat a
// change.
func (b *Bridge) forward(ctx context.Context, req request, body []byte) ([][]byte, error) {
	params := parseParams(req.Params)
	for attempt := 1; ; attempt++ {
		if b.baseURL == "" {
			url, err := b.Daemon(ctx)
			if err != nil {
				return nil, err
			}
			b.baseURL = url
		}
		answers, err := b.send(ctx, req.Method, params, body)
		if err == nil {
			return answers, nil
		}
		b.baseURL = ""
		var unreachable *unreachableError
		if !errors.As(err, &unreachable) {
			return nil, err
		}
		if unreachable.maybeReceived && !repeatable(req.Method, params.Name) {
			return nil, fmt.Errorf("the Ticketer daemon didn't answer, so the change may or may not have been made. "+
				"Check before you try again (%w)", err)
		}
		if attempt == 3 || ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("can't reach the Ticketer daemon: %w", err)
		}
		slog.Warn("the daemon is gone; looking for it again", "error", err)
	}
}

// unreachableError reports that the daemon didn't answer.
type unreachableError struct {
	err           error
	maybeReceived bool // the request may have arrived
}

func (e *unreachableError) Error() string { return e.err.Error() }
func (e *unreachableError) Unwrap() error { return e.err }

// repeatable reports whether a request can be sent twice.
func repeatable(method, name string) bool {
	if method != "tools/call" {
		return true
	}
	for _, t := range tools {
		if t.name == name {
			return t.effect == reads
		}
	}
	return false // a tool of a newer daemon
}

// params are the parameters that also go in HTTP headers.
type params struct {
	Name string // of a tool or prompt
	URI  string // of a resource
	// Version is the MCP version, in the ones without an initialize.
	Version string
}

func parseParams(raw json.RawMessage) params {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields) // The daemon reports what is wrong with them.
	text := func(m map[string]json.RawMessage, key string) string {
		var s string
		_ = json.Unmarshal(m[key], &s)
		return s
	}
	var meta map[string]json.RawMessage
	_ = json.Unmarshal(fields["_meta"], &meta)
	return params{
		Name:    text(fields, "name"),
		URI:     text(fields, "uri"),
		Version: text(meta, "io.modelcontextprotocol/protocolVersion"),
	}
}

// send makes one HTTP request to the daemon.
func (b *Bridge) send(ctx context.Context, method string, p params, body []byte) ([][]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+Path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if len(body) >= bigBody {
		req.Header.Set("Expect", "100-continue")
	}
	if p.Version != "" {
		req.Header.Set("Mcp-Protocol-Version", p.Version)
		req.Header.Set("Mcp-Method", headerValue(method))
		switch method {
		case "tools/call", "prompts/get":
			req.Header.Set("Mcp-Name", headerValue(p.Name))
		case "resources/read":
			req.Header.Set("Mcp-Name", headerValue(p.URI))
		}
	} else if b.version != "" && method != "initialize" {
		req.Header.Set("Mcp-Protocol-Version", b.version)
	}

	res, err := b.client.Do(req)
	if err != nil {
		var op *net.OpError
		dialing := errors.As(err, &op) && op.Op == "dial"
		return nil, &unreachableError{err: err, maybeReceived: !dialing}
	}
	defer func() { _ = res.Body.Close() }()
	content, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, &unreachableError{err: err, maybeReceived: true}
	}

	answers := [][]byte{content}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		answers = eventData(content)
	}
	if len(answers) == 0 {
		return nil, errors.New("the Ticketer daemon sent an empty answer")
	}
	for i, a := range answers {
		var line bytes.Buffer
		if err := json.Compact(&line, a); err != nil || !isMessage(a) {
			return nil, fmt.Errorf("the Ticketer daemon refused the request: %s", refusal(res.StatusCode, content))
		}
		answers[i] = line.Bytes()
	}
	if method == "initialize" {
		b.version = negotiated(answers)
	}
	return answers, nil
}

func isMessage(b []byte) bool {
	var m struct {
		Version string `json:"jsonrpc"`
	}
	return json.Unmarshal(b, &m) == nil && m.Version != ""
}

// refusal is what an answer that isn't JSON-RPC says is wrong.
func refusal(status int, content []byte) string {
	var apiErr struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(content, &apiErr) == nil && apiErr.Message != "" {
		return apiErr.Message
	}
	return fmt.Sprintf("%d %s: %.200s", status, http.StatusText(status), bytes.TrimSpace(content))
}

func negotiated(answers [][]byte) string {
	var m struct {
		Result struct {
			Version string `json:"protocolVersion"`
		} `json:"result"`
	}
	for _, a := range answers {
		_ = json.Unmarshal(a, &m)
	}
	return m.Result.Version
}

// eventData returns the data of each server-sent event in body.
func eventData(body []byte) [][]byte {
	var out [][]byte
	var data []byte
	for line := range bytes.Lines(append(body, "\n\n"...)) {
		line = bytes.TrimRight(line, "\r\n")
		if d, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			data = append(append(data, d...), '\n')
		} else if len(line) == 0 && len(bytes.TrimSpace(data)) > 0 {
			out = append(out, data)
			data = nil
		}
	}
	return out
}

// headerValue encodes s for MCP's headers, which must be plain ASCII.
func headerValue(s string) string {
	plain := s == strings.TrimSpace(s) && !strings.HasPrefix(s, "=?base64?")
	for _, r := range s {
		plain = plain && r >= ' ' && r <= '~'
	}
	if plain {
		return s
	}
	return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
}
