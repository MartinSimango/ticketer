//go:build unit

package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

func TestUsage(t *testing.T) {
	tickets := `[{"ticket":"WEB-012","agent":"codex","tokens":{"input":88300,"cached":1410200,"output":12000,"counted":true}},
		{"ticket":"WEB-014","agent":"claude","tokens":{"input":900,"cached":0,"output":7,"counted":false}},
		{"ticket":"WEB-015","agent":"gemini","tokens":{"input":0,"cached":0,"output":0,"counted":false}}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/projects/WEB/usage", r.URL.Path)
		_, _ = io.WriteString(w, `{"windows":[{"window":"day","since":"2026-01-02T00:00:00.000Z","tokens":{"input":0,"cached":0,"output":0,"counted":true}},
			{"window":"month","since":"2026-01-01T00:00:00.000Z","tokens":{"input":89200,"cached":1410200,"output":12007,"counted":false}}],"tickets":`+tickets+`}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(serverEnv, srv.URL)

	r := onTerminal("", "usage", "WEB")
	assert.Zero(t, r.code, r.errOut)
	for _, want := range []string{
		`THIS +TOTAL +NEW INPUT +OUTPUT +CACHED`, `day +0 +0 +0 +0`, `month +101,207 +89,200 +12,007 +1,410,200 +and more that wasn't counted`,
		`WEB-012 +Codex +100,300 +88,300 +12,000 +1,410,200`, `WEB-014 +Claude +907 .*and more`, `WEB-015 +Gemini CLI +not counted`,
	} {
		assert.Regexp(t, want, r.out)
	}
	tickets = "[]"
	assert.NotContains(t, onTerminal("", "usage", "WEB").out, "TICKET")
}

func TestTicketTokens(t *testing.T) {
	run := api.AgentRun{Status: api.AgentRunStarted, State: api.AgentWorking, TicketTokens: api.Tokens{Counted: true}}
	assert.Empty(t, ticketTokens([]api.AgentRun{run}), "it said nothing yet")
	run.TicketTokens = api.Tokens{Input: 16389, Cached: 97834, Output: 802, Counted: true}
	assert.Equal(t, "17,191 (16,389 new input, 802 output), and 97,834 from the cache", ticketTokens([]api.AgentRun{run}))
	run.TicketTokens.Counted = false
	assert.Contains(t, ticketTokens([]api.AgentRun{run}), "at least 17,191 ")
	run.EndedAt, run.TicketTokens = "2026-01-02T03:04:05.000Z", api.Tokens{}
	assert.Equal(t, "not counted", ticketTokens([]api.AgentRun{run}))
	assert.Empty(t, ticketTokens(nil))
}
