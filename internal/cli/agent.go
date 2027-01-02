package cli

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/agentkind"
	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) agentCommand() *cobra.Command {
	list := &cobra.Command{
		Use:   "list",
		Short: "List the agents that are at work on tickets, or wait for you",
		Long: "List the agents that are at work on tickets, or wait for you. With --all, also\n" +
			"the last one of each other ticket, and how it ended.",
		Example:           "  ticketer agent list --project WEB",
		Args:              arguments(),
		ValidArgsFunction: completeArgs(),
		RunE:              a.listAgents,
	}
	list.Flags().String("project", "", "only this `project`")
	list.Flags().Bool("all", false, "also those that have ended")
	completeFlag(list, "project", a.completeProject)

	stop := &cobra.Command{
		Use:   "stop <ticket>",
		Short: "Stop the agent that is at work on a ticket",
		Long: "Stop the agent that is at work on a ticket. What it changed stays, and so do its\n" +
			"session and the place of the ticket.",
		Args:              arguments("ticket"),
		ValidArgsFunction: completeArgs(a.completeTicket),
		RunE:              a.stopAgent,
	}

	attach := &cobra.Command{
		Use:   "attach <ticket>",
		Short: "Open the session of a ticket's agent in this terminal",
		Long: "Open the session of a ticket's agent in this terminal, to see what it does or to\n" +
			"talk to it. Claude can be joined while it is at work. The others can't: wait\n" +
			"until they have ended, or stop them first.",
		Args:              arguments("ticket"),
		ValidArgsFunction: completeArgs(a.completeTicket),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client(cmd)
			if err != nil {
				return err
			}
			run, err := ticketAgent(cmd.Context(), c, args[0])
			if err != nil {
				return err
			}
			return a.attach(cmd, run)
		},
	}
	agent := a.usesAPI(a.printsJSON(&cobra.Command{Use: "agent", Short: "See, stop and open the agents that work on tickets"}))
	agent.AddCommand(list, stop, attach)
	return agent
}

func (a *app) listAgents(cmd *cobra.Command, _ []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	params := api.ListAgentRunsParams{Project: given(cmd, "project")}
	if all, _ := cmd.Flags().GetBool("all"); !all {
		params.Active = new(true)
	}
	runs, err := c.ListAgentRuns(cmd.Context(), params)
	if err != nil {
		return err
	}
	rows := make([][]string, len(runs))
	for i, r := range runs {
		rows[i] = []string{r.Ticket, agentkind.Title(string(r.Agent)), string(r.Purpose), agentState(r), tokensCell(r), localTime(r.CreatedAt), r.Error}
	}
	return a.table("agents", []string{"TICKET", "AGENT", "TO", "STATE", "TOKENS", "STARTED", "ERROR"}, rows)
}

// tokensCell is what a run used, without what came from a cache.
func tokensCell(r api.AgentRun) string {
	switch total := client.Thousands(r.Tokens.Input + r.Tokens.Output); {
	case r.Tokens.Counted:
		return total
	case r.Status == api.AgentRunStarted && !client.AtWork(r):
		return "not counted"
	}
	return ""
}

// agentState is what an agent does, for people.
func agentState(r api.AgentRun) string {
	switch r.State {
	case api.AgentWaiting:
		return "waiting for you"
	case api.AgentUnknown:
		if r.EndedAt != "" {
			return "ended"
		}
	}
	return string(r.State)
}

// ticketAgent is the agent that says most about a ticket: see client.CurrentRuns.
func ticketAgent(ctx context.Context, c *client.Client, ticket string) (api.AgentRun, error) {
	runs, err := c.ListAgentRuns(ctx, api.ListAgentRunsParams{Ticket: &ticket})
	if err != nil {
		return api.AgentRun{}, err
	}
	for _, r := range client.CurrentRuns(runs) { // they are all of one ticket
		return r, nil
	}
	return api.AgentRun{}, fmt.Errorf("no agent was started on %s", ticket)
}

func (a *app) stopAgent(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	run, err := ticketAgent(cmd.Context(), c, args[0])
	if err != nil {
		return err
	}
	if run, err = c.StopAgentRun(cmd.Context(), run.Id); err != nil {
		return err
	}
	return a.say("Stopped %s on %s", agentkind.Title(string(run.Agent)), run.Ticket)
}

// attach opens the session of an agent.
func (a *app) attach(cmd *cobra.Command, run api.AgentRun) error {
	name := agentkind.Title(string(run.Agent))
	switch {
	case !a.interactive:
		return &usageError{"there is no terminal to open the agent in"}
	case run.Command == "":
		return errors.New(name + " has no session on " + run.Ticket + " to open")
	case client.AtWork(run) && run.Agent != api.AgentClaude:
		// Two programs would write to one session.
		return fmt.Errorf(`%s is still at work on %[2]s, and can't be joined. Wait until it has ended, or stop it with "ticketer agent stop %[2]s"`, name, run.Ticket)
	}
	// The daemon built it, with the folder and the session quoted.
	session := exec.CommandContext(cmd.Context(), "sh", "-c", run.Command) //nolint:gosec
	session.Stdin, session.Stdout, session.Stderr = a.in, a.out, a.errOut
	return session.Run()
}
