package service

import (
	"context"
	"slices"
	"time"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// ticketTokens returns what the agents of each ticket used in all. Each filter
// can be nil, and purpose is an api.AgentPurpose as a string.
func ticketTokens(ctx context.Context, q *storage.Queries, projectID, ticketID, purpose any) (of func(ticket string) api.Tokens, err error) {
	rows, err := q.ListTicketTokens(ctx, db.ListTicketTokensParams{ProjectID: projectID, TicketID: ticketID, Purpose: purpose})
	out := make(map[string]api.Tokens, len(rows))
	for _, r := range rows {
		out[r.TicketID] = api.Tokens{Input: r.Input, Cached: r.Cached, Output: r.Output, Counted: r.Uncounted == 0}
	}
	return func(ticket string) api.Tokens {
		if t, ok := out[ticket]; ok {
			return t
		}
		return api.Tokens{Counted: true} // nothing was started
	}, err
}

// Usage returns what the agents of a project used, by the calendar of this
// computer.
func (s *AgentService) Usage(ctx context.Context, project string) (*api.ProjectUsage, error) {
	out := &api.ProjectUsage{Windows: []api.UsageWindow{}, Tickets: []api.TicketUsage{}}
	now := time.Now()
	err := s.store.ReadTx(ctx, func(q *storage.Queries) error {
		p, err := getProject(ctx, q, project)
		if err != nil {
			return err
		}
		for _, window := range []api.UsageWindowWindow{api.UsageDay, api.UsageMonth} {
			since := storage.FormatTime(windowStart(window, now))
			sum, err := q.SumTokenUsage(ctx, db.SumTokenUsageParams{ProjectID: p.ID, At: since})
			if err != nil {
				return err
			}
			uncounted, err := q.ListUncountedRuns(ctx, db.ListUncountedRunsParams{ProjectID: p.ID, CreatedAt: since})
			if err != nil {
				return err
			}
			out.Windows = append(out.Windows, api.UsageWindow{Window: window, Since: since, Tokens: api.Tokens{
				Input: sum.Input, Cached: sum.Cached, Output: sum.Output, Counted: len(uncounted) == 0,
			}})
			if window != api.UsageMonth {
				continue
			}
			rows, err := q.ListTokenUsage(ctx, db.ListTokenUsageParams{ProjectID: p.ID, At: since})
			if err != nil {
				return err
			}
			for _, r := range rows {
				out.Tickets = append(out.Tickets, api.TicketUsage{Ticket: r.TicketID, Agent: api.AgentKind(r.Agent), Tokens: api.Tokens{
					Input: r.Input, Cached: r.Cached, Output: r.Output, Counted: true,
				}})
			}
			for _, r := range uncounted {
				i := slices.IndexFunc(out.Tickets, func(t api.TicketUsage) bool { return t.Ticket == r.TicketID && string(t.Agent) == r.Agent })
				if i < 0 {
					out.Tickets = append(out.Tickets, api.TicketUsage{Ticket: r.TicketID, Agent: api.AgentKind(r.Agent)})
				} else {
					out.Tickets[i].Tokens.Counted = false
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// windowStart is when the window that now is in began.
func windowStart(window api.UsageWindowWindow, now time.Time) time.Time {
	year, month, day := now.Date()
	if window == api.UsageMonth {
		day = 1
	}
	return time.Date(year, month, day, 0, 0, 0, 0, now.Location())
}
