package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/MartinSimango/ticketer/internal/agentkind"
	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// agentMark is what a card says about the ticket's agent, or empty if it is over.
// It is short, as a card can have 18 columns; the details name the agent.
func (m *model) agentMark(ticket string) string {
	switch r := m.agents[ticket]; r.State {
	case api.AgentWaiting:
		return "? asks you"
	case api.AgentStarting, api.AgentWorking:
		if r.Purpose == api.AgentRefine {
			return "▶ refines"
		}
		return "▶ works"
	}
	return ""
}

// agentText is what the details say about the ticket's agent.
func (m *model) agentText(ticket string) string {
	r, ok := m.agents[ticket]
	if !ok {
		return ""
	}
	name := agentkind.Title(string(r.Agent))
	did := name + " was started " + localTime(r.CreatedAt)
	if r.Purpose == api.AgentRefine {
		did = name + " was started to refine it " + localTime(r.CreatedAt)
	}
	switch {
	case r.Status == api.AgentRunFailed:
		return name + " wasn't started " + localTime(r.CreatedAt) + ": " + r.Error
	case r.State == api.AgentWaiting:
		return did + ", waits for you"
	case r.State == api.AgentUnknown && r.EndedAt != "":
		return did + ", ended"
	case r.State == api.AgentUnknown:
		return did
	case r.Error != "":
		return did + ", failed: " + r.Error
	}
	return did + ", " + string(r.State)
}

// tokensText is what all agents of the ticket used.
func (m *model) tokensText(ticket string) string {
	r, ok := m.agents[ticket]
	if !ok {
		return ""
	}
	return client.TicketTokensText(r)
}

// stopAgent asks whether to stop the agent of a ticket.
func (m *model) stopAgent(t api.Ticket) tea.Cmd {
	r, ok := m.agents[t.Id]
	if !ok || !client.AtWork(r) {
		m.fail("No agent is at work on " + t.Id)
		return nil
	}
	ctx, c := m.ctx, m.api
	name := agentkind.Title(string(r.Agent))
	m.ask = &question{
		text: fmt.Sprintf("Stop %s on %s? (y/n) What it changed stays.", name, t.Id),
		yes: func() tea.Cmd {
			m.say("Stopping " + name + "…")
			return m.write(func() tea.Msg {
				run, err := c.StopAgentRun(ctx, r.Id)
				return stopped{run, err}
			})
		},
	}
	return nil
}
