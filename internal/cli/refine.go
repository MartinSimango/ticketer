package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/agentkind"
	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// refineAction is the action of the plugin refine, which comes with Ticketer.
const refineAction = "refine.start"

// startWait is how long to wait for news of an agent that is being started.
var startWait = 20 * time.Second

func (a *app) refineCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "refine <ticket>",
		Short: "Let an agent find out what a ticket needs, or answer what it asks",
		Long: "Let an agent find out what a ticket needs. It reads the code, asks you what is\n" +
			"unclear, and proposes a spec; it changes nothing. This does what comes next: it\n" +
			"starts the agent, or asks you what waits for your answer. config.lua says which\n" +
			"agent.\n\n" +
			"It needs the plugin refine, which comes with Ticketer: \"ticketer plugin enable\n" +
			"refine\".",
		Args:              arguments("ticket"),
		ValidArgsFunction: completeArgs(a.completeTicket),
		RunE:              a.refineTicket,
	}
	cmd.Flags().Bool("discuss", false, "open the agent's session in this terminal, to talk about the ticket")
	cmd.Flags().Bool("again", false, "refine a ticket that was refined already, without asking")
	return cmd
}

func (a *app) refineTicket(cmd *cobra.Command, args []string) error {
	ctx, ticket := cmd.Context(), args[0]
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	// last is the last start of an agent on the ticket, if there was one.
	last := func() (run api.AgentRun, err error) {
		runs, err := c.ListAgentRuns(ctx, api.ListAgentRunsParams{Ticket: &ticket})
		if len(runs) > 0 {
			run = runs[0]
		}
		return run, err
	}
	before, err := last()
	if err != nil {
		return err
	}
	if discuss, _ := cmd.Flags().GetBool("discuss"); discuss {
		return a.discuss(cmd, ticket, before)
	}
	waiting, err := c.ListQuestions(ctx, api.ListQuestionsParams{Ticket: &ticket})
	if err != nil {
		return err
	}
	if left := waitingText(ticket, waiting); left != "" {
		if !a.interactive {
			return a.say("Waiting for you: %s", left)
		}
		return a.answerQuestions(cmd, args)
	}

	t, err := c.GetTicket(ctx, ticket)
	if err != nil {
		return err
	}
	again, _ := cmd.Flags().GetBool("again")
	if t.Refined && !again {
		if !a.interactive {
			return &usageError{t.Id + " was refined already. Use --again to refine it once more"}
		}
		if !a.agrees(t.Id + " was refined already, and you approved its spec. Refine it again?") {
			return errors.New("nothing was started")
		}
		again = true
	}
	action := api.ActionRun{Ticket: ticket}
	if again {
		action.Config = &map[string]any{"again": true}
	}

	var refused *client.Error
	if _, err := c.RunAction(ctx, refineAction, action); errors.As(err, &refused) && refused.Code == "not_found" {
		return errors.New(`the plugin refine isn't running. "ticketer plugin enable refine" enables it, and "ticketer plugin list" shows what is wrong with it`)
	} else if err != nil {
		return err
	}
	for end := time.Now().Add(startWait); ; time.Sleep(200 * time.Millisecond) {
		run, err := last()
		switch {
		case err != nil:
			return err
		case run.Id != before.Id && run.Status == api.AgentRunFailed:
			return errors.New(agentkind.Title(string(run.Agent)) + " wasn't started: " + run.Error)
		case run.Id != before.Id && run.Status == api.AgentRunStarted:
			return a.say(`%s is refining %s. What it needs from you will be in "ticketer questions"`, agentkind.Title(string(run.Agent)), run.Ticket)
		case time.Now().After(end):
			return a.say(`The agent is being started. "ticketer ticket show %s" tells how that went`, ticket)
		}
	}
}

// discuss opens the session that refines a ticket.
func (a *app) discuss(cmd *cobra.Command, ticket string, run api.AgentRun) error {
	if run.Purpose != api.AgentRefine || run.Command == "" {
		return fmt.Errorf(`no agent refines %[1]s. "ticketer ticket refine %[1]s" starts one`, ticket)
	}
	return a.attach(cmd, run)
}
