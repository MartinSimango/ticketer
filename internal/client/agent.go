package client

import "github.com/MartinSimango/ticketer/internal/server/api"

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
