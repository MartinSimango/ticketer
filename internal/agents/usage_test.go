//go:build unit && !windows

package agents_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/agents"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// add adds to a log of an agent, as the real ones look without their texts.
func (f *fixture) add(path, text string) {
	f.Helper()
	require.NoError(f, os.MkdirAll(filepath.Dir(path), 0o755))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	require.NoError(f, err)
	_, err = file.WriteString(text)
	require.NoError(f, err)
	require.NoError(f, file.Close())
}

// used waits until the last run of a ticket has used these tokens.
func (f *fixture) used(ticket string, input, cached, output int64) (out api.AgentRun) {
	f.Helper()
	want := api.Tokens{Input: input, Cached: cached, Output: output, Counted: true}
	if !assert.Eventually(f, func() bool {
		out = f.last(ticket)
		return out.Tokens == want
	}, 10*time.Second, 5*time.Millisecond) {
		require.Equal(f, want, out.Tokens)
	}
	return out
}

func stamp(after time.Duration) string {
	return time.Now().Add(after).UTC().Format("2006-01-02T15:04:05.000Z")
}

func codexMeta(id, session string) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"session_meta","payload":{"id":%q,"session_id":%q}}`+"\n", stamp(0), id, session)
}

// codexTokens is the total of a log so far.
func codexTokens(at string, input, cached, output int) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"cache_write_input_tokens":0,"output_tokens":%d,"reasoning_output_tokens":1,"total_tokens":%d}},"rate_limits":{}}}`+"\n", at, input, cached, output, input+output)
}

func TestUsage_Codex(t *testing.T) {
	agents.FollowOften(t)
	f := withAgents(t)
	day := func(d string) string { return filepath.Join(os.Getenv("CODEX_HOME"), "sessions", "2027", "01", d) }
	log := filepath.Join(day("02"), "rollout-2027-01-02T12-00-00-th1.jsonl")
	f.file("live", "")
	f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, api.Tokens{}, f.last("WEB-001").Tokens, "nothing is known yet")

	f.add(log, codexMeta("th1", "th1")+`{"timestamp":"`+stamp(0)+`","payload":{"type":"token_count","info":null}}`+"\n")
	f.add(log, codexTokens(stamp(0), 1000, 800, 50))
	f.used("WEB-001", 200, 800, 50)
	half := codexTokens(stamp(0), 3000, 2500, 90)
	f.add(log, half[:60])
	time.Sleep(50 * time.Millisecond)
	f.used("WEB-001", 200, 800, 50)
	f.add(log, half[60:])
	f.used("WEB-001", 500, 2500, 90)

	// A subagent has a log of its own, and other sessions don't count.
	f.add(filepath.Join(day("03"), "rollout-2027-01-03T00-00-00-th2.jsonl"), codexMeta("th2", "th1")+codexMeta("th1", "th1")+codexTokens(stamp(0), 100, 40, 5))
	f.add(filepath.Join(day("02"), "rollout-2027-01-02T12-00-01-th3.jsonl"), codexMeta("th3", "th3")+codexTokens(stamp(0), 7000, 0, 7))
	f.used("WEB-001", 560, 2540, 95)

	// The next daemon counts nothing twice.
	f.starter.Stop()
	f.start()
	f.add(log, codexTokens(stamp(0), 4000, 3000, 100))
	f.used("WEB-001", 1060, 3040, 105)

	// What it wrote last is counted after its end.
	f.starter.Stop()
	f.remove("live")
	time.Sleep(50 * time.Millisecond)
	f.add(log, codexTokens(stamp(0), 5000, 4000, 110))
	f.start()
	f.becomes("WEB-001", api.AgentUnknown)
	f.used("WEB-001", 1060, 4040, 115)

	// The log goes on with the next turn, which only counts what is new.
	time.Sleep(5 * time.Millisecond)
	f.file("live", "")
	resumed, err := f.starter.Resume(events.WithOrigin(t.Context(), "plugin:x", 1), agents.Cause{Origin: "plugin:x"}, "WEB-001")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return f.calls() == 2 }, 10*time.Second, 5*time.Millisecond)
	f.add(log, codexTokens(stamp(0), 5500, 4400, 120))
	run := f.used("WEB-001", 100, 400, 10)
	assert.Equal(t, resumed.Id, run.Id)
	assert.Equal(t, api.Tokens{Input: 1160, Cached: 4440, Output: 125, Counted: true}, run.TicketTokens)

	// The project used it too, also when the ticket is gone.
	want := api.Tokens{Input: 1160, Cached: 4440, Output: 125, Counted: true}
	require.NoError(t, f.tickets.Delete(t.Context(), "WEB-001"))
	usage, err := f.runs.Usage(t.Context(), "web")
	require.NoError(t, err)
	assert.Equal(t, []api.TicketUsage{{Ticket: "WEB-001", Agent: api.AgentCodex, Tokens: want}}, usage.Tickets)
	require.Len(t, usage.Windows, 2)
	for _, w := range usage.Windows {
		assert.Equal(t, want, w.Tokens, w.Window)
	}
}

func claudeTokens(at, id string, input, written, cached, output int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"role":"assistant","usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":%d}}}`+"\n", at, id, input, written, cached, output)
}

func TestUsage_Claude(t *testing.T) {
	agents.FollowOften(t)
	agents.Settle(t)
	f := setup(t)
	f.listed(map[string]any{"id": "s1", "state": "working", "status": "busy"})
	folder := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-code")
	log := filepath.Join(folder, "s1-aaaa.jsonl")
	f.add(log, `{"type":"user","timestamp":"`+stamp(0)+`","message":{"content":"about \"usage\""}}`+"\nnot JSON, \"usage\"\n"+claudeTokens(stamp(-time.Hour), "m0", 9, 9, 9, 9))
	f.add(filepath.Join(folder, "s12-bbbb.jsonl"), claudeTokens(stamp(time.Minute), "x", 7000, 0, 0, 7))
	f.try(agents.Request{Ticket: "WEB-001"})

	// A message is written once for each of its parts.
	f.add(log, claudeTokens(stamp(0), "m1", 2, 1000, 0, 10)+claudeTokens(stamp(0), "m1", 2, 1000, 0, 30))
	f.used("WEB-001", 1002, 0, 30)
	f.add(log, claudeTokens(stamp(0), "m1", 2, 1000, 0, 40)+claudeTokens(stamp(0), "m2", 3, 100, 1000, 5))
	f.add(filepath.Join(folder, "s1-aaaa", "subagents", "agent-1.jsonl"), claudeTokens(stamp(0), "m3", 1, 0, 500, 6))
	f.used("WEB-001", 1106, 1500, 51)

	// What it wrote just before it was stopped counts too.
	f.starter.Stop()
	f.add(log, claudeTokens(stamp(0), "m4", 1, 0, 0, 1))
	f.file("agents.json", "[]")
	f.start()
	f.becomes("WEB-001", api.AgentUnknown)
	f.used("WEB-001", 1107, 1500, 52)
}

func TestUsage_Opencode(t *testing.T) {
	agents.FollowOften(t)
	f := withAgents(t)
	message := func(after time.Duration, input, read, write, output, reasoning int, child string) string {
		return fmt.Sprintf(`{"type":"assistant","time":{"created":%d},"tokens":{"input":%d,"output":%d,"reasoning":%d,"cache":{"read":%d,"write":%d}},"content":[{"type":"text","text":"x"},{"type":"tool","state":{"metadata":{"sessionID":%q}}}]}`,
			time.Now().Add(after).UnixMilli(), input, output, reasoning, read, write, child)
	}
	f.file("live", "")
	f.try(agents.Request{Ticket: "WEB-001", Agent: "opencode"})
	// The subagent names its parent, which mustn't go round in circles.
	f.file("export-ses_2", `{"messages":[`+message(0, 5, 0, 0, 1, 0, "ses_1")+`]}`)
	f.file("export-ses_1", `{"info":{},"messages":[{"type":"user","text":"hi"},`+message(-time.Hour, 900, 0, 0, 9, 0, "")+`,`+message(0, 100, 50, 20, 10, 4, "ses_2")+`]}`)
	f.used("WEB-001", 125, 50, 15)
	f.file("export-ses_1", "An error") // that takes nothing back
	time.Sleep(50 * time.Millisecond)
	f.used("WEB-001", 125, 50, 15)
}

// Not counted is something else than nothing.
func TestUsage_NotCounted(t *testing.T) {
	agents.FollowOften(t)
	f := withAgents(t)
	f.file("live", "")
	f.try(agents.Request{Ticket: "WEB-001", Agent: "gemini"})
	run := f.last("WEB-001")
	assert.True(t, run.TicketTokens.Counted, "it may still tell")
	f.remove("live")
	run = f.becomes("WEB-001", api.AgentFinished)
	assert.Equal(t, []api.Tokens{{}, {}}, []api.Tokens{run.Tokens, run.TicketTokens})
	usage, err := f.runs.Usage(t.Context(), "WEB")
	require.NoError(t, err)
	assert.Equal(t, []api.TicketUsage{{Ticket: "WEB-001", Agent: api.AgentGemini}}, usage.Tickets)
	assert.False(t, usage.Windows[0].Tokens.Counted)

	// One that failed to start used nothing.
	f.file("fail", "no login")
	require.Equal(t, api.AgentRunFailed, f.try(agents.Request{Ticket: "WEB-002", Agent: "gemini"}).Status)
	assert.True(t, f.last("WEB-002").TicketTokens.Counted)
}
