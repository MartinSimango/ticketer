package service

import (
	"context"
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

// List returns the last start of an agent for each ticket that had one, newest
// first. project is a key or id, and ticket an id; "" is for all.
func (s *AgentService) List(ctx context.Context, project, ticket string) ([]api.AgentRun, error) {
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
		for _, row := range rows {
			out = append(out, ToAgentRun(row))
		}
		return err
	})
	return out, err
}

// ToAgentRun is a stored run as the API shows it.
func ToAgentRun(r db.AgentRun) api.AgentRun {
	return api.AgentRun{
		Id: strconv.FormatInt(r.ID, 10), Ticket: r.TicketID, Agent: api.AgentKind(r.Agent), Command: openCommand(r), StartedBy: r.StartedBy, Purpose: api.AgentPurpose(r.Purpose), Status: api.AgentRunStatus(r.Status),
		Model: r.Model, Effort: r.Effort, Folder: r.Folder, Session: r.Session, Error: r.Error, CreatedAt: r.CreatedAt,
	}
}

// openCommand is the command that opens the session of a run that was started.
func openCommand(r db.AgentRun) string {
	if r.Status != string(api.AgentRunStarted) {
		return ""
	}
	return agentkind.OpenCommand(r.Agent, r.Session, r.Folder)
}
