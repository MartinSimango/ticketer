//go:build unit

package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAgents(t *testing.T) {
	const (
		failed  = `{"id":"9","ticket":"WEB-001","agent":"gemini","purpose":"work","status":"failed","state":"failed","error":"Codex is still at work","created_at":"2026-01-02T03:04:05.000Z"}`
		working = `{"id":"7","ticket":"WEB-001","agent":"codex","purpose":"refine","status":"started","state":"working","session":"th1","command":"echo opened","tokens":{"input":16389,"cached":97834,"output":802,"counted":true},"created_at":"2026-01-02T03:04:05.000Z"}`
		asks    = `{"id":"5","ticket":"WEB-002","agent":"codex","purpose":"refine","status":"started","state":"waiting","ended_at":"2026-01-02T03:04:05.000Z","command":"echo opened","created_at":"2026-01-02T03:04:05.000Z"}`
	)
	runs := "[" + failed + "," + working + "]"
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, `{"id":"7","ticket":"WEB-001","agent":"codex","state":"stopped"}`)
			return
		}
		_, _ = io.WriteString(w, runs)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(serverEnv, srv.URL)

	r := onTerminal("", "agent", "stop", "WEB-001")
	assert.Equal(t, "Stopped Codex on WEB-001\n", r.out, r.errOut)
	assert.Equal(t, []string{"GET /api/v1/agent-runs?ticket=WEB-001", "POST /api/v1/agent-runs/7/stop"}, asked, "the one at work, not the last that failed")

	r = onTerminal("", "agent", "attach", "WEB-001")
	assert.Equal(t, exitError, r.code)
	assert.Contains(t, r.errOut, `Codex is still at work on WEB-001, and can't be joined. Wait until it has ended, or stop it with "ticketer agent stop WEB-001"`)
	assert.Empty(t, r.out)

	asked, runs = nil, "["+asks+"]"
	r = onTerminal("", "agent", "list", "--project", "WEB")
	assert.Equal(t, []string{"GET /api/v1/agent-runs?active=true&project=WEB"}, asked)
	assert.Regexp(t, `WEB-002 +Codex +refine +waiting for you`, r.out)
	assert.Contains(t, r.out, "not counted", "it said nothing")
	assert.Equal(t, "opened\n", onTerminal("", "agent", "attach", "WEB-002").out, "its turn is over")
	runs = "[" + working + "]"
	assert.Regexp(t, `WEB-001 +Codex +refine +working +17,191 `, onTerminal("", "agent", "list").out)
	asked = nil
	onTerminal("", "agent", "list", "--all")
	assert.Equal(t, []string{"GET /api/v1/agent-runs"}, asked)

	runs = "[]"
	assert.Contains(t, onTerminal("", "agent", "stop", "WEB-003").errOut, "no agent was started on WEB-003")
}
