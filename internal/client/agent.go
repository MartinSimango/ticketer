package client

import (
	"strconv"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// AtWork says that an agent can be stopped. One that asked something has ended
// its turn, and waits for the user all the same.
func AtWork(r api.AgentRun) bool {
	return r.EndedAt == "" && (r.State == api.AgentStarting || r.State == api.AgentWorking || r.State == api.AgentWaiting)
}

// CurrentRuns picks the agent that says most about each ticket, out of those that
// ListAgentRuns gives: the one at work, or else the one that something happened
// to last. A start that failed since another agent was at work is old news once
// that one has ended.
func CurrentRuns(runs []api.AgentRun) map[string]api.AgentRun {
	at := func(r api.AgentRun) string { return max(r.CreatedAt, r.EndedAt) }
	out := map[string]api.AgentRun{}
	for _, r := range runs { // the newest first
		best, known := out[r.Ticket]
		if !known || !AtWork(best) && (AtWork(r) || at(r) > at(best)) {
			out[r.Ticket] = r
		}
	}
	return out
}

// TokensText says for people how many tokens were used. What came from a cache
// is apart, as it costs far less.
func TokensText(t api.Tokens) string {
	if !t.Counted && t == (api.Tokens{}) {
		return "not counted"
	}
	text := Thousands(t.Input+t.Output) + " (" + Thousands(t.Input) + " new input, " + Thousands(t.Output) + " output), and " + Thousands(t.Cached) + " from the cache"
	if !t.Counted {
		text = "at least " + text
	}
	return text
}

// TicketTokensText is TokensText for all agents of the ticket of a run, or empty
// if there is nothing to say yet.
func TicketTokensText(r api.AgentRun) string {
	none := r.TicketTokens.Input+r.TicketTokens.Cached+r.TicketTokens.Output == 0
	if none && (r.TicketTokens.Counted || AtWork(r)) {
		return ""
	}
	return TokensText(r.TicketTokens)
}

// Thousands writes a number as 12,345.
func Thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
