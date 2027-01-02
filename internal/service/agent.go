package service

import (
	"context"
	"slices"
	"strconv"

	"github.com/MartinSimango/ticketer/internal/agentkind"
	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// AgentService tells which agents were started on tickets. Package agents
// starts them.
type AgentService struct {
	store *storage.Store
}

// NewAgentService builds an AgentService.
func NewAgentService(store *storage.Store) *AgentService { return &AgentService{store: store} }

// List returns the last start of an agent for each ticket that had one, and
// earlier ones that are still at work, newest first. project is a key or id, and
// ticket an id; "" is for all. With active, those that have ended are left out,
// unless they wait for the user.
func (s *AgentService) List(ctx context.Context, project, ticket string, active bool) ([]api.AgentRun, error) {
	out := []api.AgentRun{}
	err := s.store.ReadTx(ctx, func(q *storage.Queries) error {
		projectID, err := optionalProject(ctx, q, project)
		if err != nil {
			return err
		}
		if ticket != "" {
			_, t, err := getTicket(ctx, q, ticket)
			if err != nil {
				return err
			}
			ticket = t.Id
		}
		rows, err := q.ListLastAgentRuns(ctx, db.ListLastAgentRunsParams{ProjectID: projectID, TicketID: optional(ticket)})
		if err != nil {
			return err
		}
		used, err := ticketTokens(ctx, q, projectID, optional(ticket), nil)
		for _, row := range rows {
			run := toAgentRun(row.AgentRun, row.Asks, used(row.AgentRun.TicketID))
			if !active || slices.Contains([]api.AgentState{api.AgentStarting, api.AgentWorking, api.AgentWaiting}, run.State) {
				out = append(out, run)
			}
		}
		return err
	})
	return out, err
}

// ShowAgentRun is a stored run as the API shows it, without what waits for the
// user.
func ShowAgentRun(ctx context.Context, q *storage.Queries, r db.AgentRun) (*api.AgentRun, error) {
	used, err := ticketTokens(ctx, q, nil, r.TicketID, nil)
	if err != nil {
		return nil, err
	}
	return new(toAgentRun(r, false, used(r.TicketID))), nil
}

// toAgentRun is a stored run as the API shows it. asks says that there is
// something about the ticket that waits for the user since the run started. An
// agent that asks ends its turn, so that isn't known from the agent itself.
func toAgentRun(r db.AgentRun, asks bool, ofTicket api.Tokens) api.AgentRun {
	state := api.AgentState(r.State)
	if asks && r.EndedAt != "" && (state == api.AgentFinished || state == api.AgentUnknown) {
		state = api.AgentWaiting
	}
	return api.AgentRun{
		Id: strconv.FormatInt(r.ID, 10), Ticket: r.TicketID, Agent: api.AgentKind(r.Agent), Command: openCommand(r), StartedBy: r.StartedBy, Purpose: api.AgentPurpose(r.Purpose), Status: api.AgentRunStatus(r.Status), State: state, EndedAt: r.EndedAt,
		Model: r.Model, Effort: r.Effort, Folder: r.Folder, Session: r.Session, Error: r.Error, CreatedAt: r.CreatedAt,
		Tokens: api.Tokens{Input: r.Input, Cached: r.Cached, Output: r.Output, Counted: r.Counted != 0}, TicketTokens: ofTicket,
	}
}

// openCommand is the command that opens the session of a run that was started.
func openCommand(r db.AgentRun) string {
	if r.Status != string(api.AgentRunStarted) {
		return ""
	}
	return agentkind.OpenCommand(r.Agent, r.Session, r.Folder)
}
