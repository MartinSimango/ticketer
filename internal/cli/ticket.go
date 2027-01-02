package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/agentkind"
	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) ticketCommand() *cobra.Command {
	ticket := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "ticket",
		Short: "List, search and change tickets",
	}))

	list := &cobra.Command{
		Use:   "list",
		Short: "List tickets by status, then position",
		Example: `  ticketer ticket list --project WEB --status in_progress
  ticketer ticket list --project WEB --json | jq -r '.[].title'`,
		Args:              arguments(),
		ValidArgsFunction: completeArgs(),
		RunE:              func(cmd *cobra.Command, _ []string) error { return a.listTickets(cmd, nil) },
	}
	search := &cobra.Command{
		Use:               "search <text>",
		Short:             "Find tickets by text in the id, title, description or labels",
		Example:           "  ticketer ticket search login --project WEB",
		Args:              arguments("text"),
		ValidArgsFunction: completeArgs(),
		RunE:              func(cmd *cobra.Command, args []string) error { return a.listTickets(cmd, &args[0]) },
	}
	for _, cmd := range []*cobra.Command{list, search} {
		cmd.Flags().String("project", "", "only this `project`")
		cmd.Flags().String("status", "", "only this `column`")
		cmd.Flags().String("label", "", "only with this `label`")
		completeFlag(cmd, "project", a.completeProject)
		completeFlag(cmd, "status", a.completeColumn(projectFlag))
		completeFlag(cmd, "label", nil)
	}

	create := &cobra.Command{
		Use:   "create <project> <title>",
		Short: "Create a ticket at the end of its column",
		Long: "Create a ticket at the end of its column: the backlog, or the first column if\n" +
			"there is no backlog, unless --status names another.",
		Example: `  ticketer ticket create WEB "Fix the login" --type bug --priority high --label auth
  git log -1 --format=%b | ticketer ticket create WEB "Review this" --description-file -`,
		Args:              arguments("project", "title"),
		ValidArgsFunction: completeArgs(a.completeProject),
		RunE:              a.createTicket,
	}
	addTicketFlags(create, a.completeColumn(projectArg), a.completeSource(projectArg))

	update := &cobra.Command{
		Use:   "update <ticket>",
		Short: "Change the given fields of a ticket",
		Long: "Change the given fields of a ticket. --label replaces all its labels. An empty\n" +
			"value clears the description, the source, the assignee or the labels.",
		Example:           `  ticketer ticket update WEB-001 --priority urgent --assignee ""`,
		Args:              arguments("ticket"),
		ValidArgsFunction: completeArgs(a.completeTicket),
		RunE:              a.updateTicket,
	}
	update.Flags().String("title", "", "title")
	addTicketFlags(update, a.completeColumn(projectOfTicket), a.completeSource(projectOfTicket))

	move := &cobra.Command{
		Use:               "move <ticket> <column>",
		Short:             "Move a ticket to a column, or within its column",
		Example:           "  ticketer ticket move WEB-001 in_progress --position 0",
		Args:              arguments("ticket", "column"),
		ValidArgsFunction: completeArgs(a.completeTicket, a.completeColumn(projectOfTicket)),
		RunE:              a.moveTicket,
	}
	move.Flags().Int("position", 0, "`place` in the column, counted from 0 (default: the end)")

	remove := &cobra.Command{
		Use:               "delete <ticket>",
		Short:             "Delete a ticket",
		Args:              arguments("ticket"),
		ValidArgsFunction: completeArgs(a.completeTicket),
		RunE:              a.deleteTicket,
	}
	addYes(remove)

	ticket.AddCommand(
		list,
		search,
		&cobra.Command{
			Use:               "show <ticket>",
			Short:             "Show a ticket with its description",
			Args:              arguments("ticket"),
			ValidArgsFunction: completeArgs(a.completeTicket),
			RunE:              a.showTicket,
		},
		create, update, move, a.answerCommand(), a.refineCommand(), remove,
	)
	return ticket
}

// addTicketFlags adds the flags for a ticket's fields, except the title.
func addTicketFlags(cmd *cobra.Command, columns, sources completer) {
	f := cmd.Flags()
	f.String("description", "", "description")
	f.String("description-file", "", "read the description from this `file`, or from stdin for -")
	f.String("type", "", "story, task, bug or epic")
	f.String("status", "", "the `column` to put it in")
	f.String("priority", "", "low, medium, high or urgent")
	f.String("effort", "", "how much work it is: none, low, medium or high")
	f.String("source", "", "the `source` it is about, if the project has several")
	f.String("assignee", "", "who works on it")
	f.StringArray("label", nil, "a `label`; repeat the flag, or separate labels with commas")
	completeFlag(cmd, "description", nil)
	completeFlag(cmd, "type", oneOf(api.Story, api.Task, api.Bug, api.Epic))
	completeFlag(cmd, "status", columns)
	completeFlag(cmd, "priority", oneOf(api.Low, api.Medium, api.High, api.Urgent))
	completeFlag(cmd, "effort", oneOf(api.EffortNone, api.EffortLow, api.EffortMedium, api.EffortHigh))
	completeFlag(cmd, "source", sources)
	completeFlag(cmd, "assignee", nil)
	completeFlag(cmd, "label", nil)
}

// ticketFields reads the flags of addTicketFlags. Those not used are nil.
func (a *app) ticketFields(cmd *cobra.Command) (api.TicketUpdate, error) {
	in := api.TicketUpdate{
		Description: given(cmd, "description"),
		Type:        (*api.TicketType)(given(cmd, "type")),
		Status:      given(cmd, "status"),
		Priority:    (*api.TicketPriority)(given(cmd, "priority")),
		Effort:      (*api.TicketEffort)(given(cmd, "effort")),
		Source:      given(cmd, "source"),
		Assignee:    given(cmd, "assignee"),
	}
	if cmd.Flags().Changed("label") {
		labels, _ := cmd.Flags().GetStringArray("label")
		in.Labels = &labels
	}
	if file := given(cmd, "description-file"); file != nil {
		if in.Description != nil {
			return in, &usageError{"--description and --description-file can't be used together"}
		}
		text, err := a.readText(*file)
		if err != nil {
			return in, fmt.Errorf("reading the description: %w", err)
		}
		in.Description = &text
	}
	return in, nil
}

// given is the value of a text flag, or nil if it wasn't used.
func given(cmd *cobra.Command, flag string) *string {
	if !cmd.Flags().Changed(flag) {
		return nil
	}
	v, _ := cmd.Flags().GetString(flag)
	return &v
}

// readText reads a file, or stdin for "-".
func (a *app) readText(path string) (string, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(a.in)
	} else {
		b, err = os.ReadFile(path)
	}
	if err == nil && !utf8.Valid(b) {
		err = errors.New("it isn't UTF-8 text")
	}
	return string(b), err
}

func (a *app) listTickets(cmd *cobra.Command, query *string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	tickets, err := c.ListTickets(cmd.Context(), api.ListTicketsParams{
		Project: given(cmd, "project"), Status: given(cmd, "status"), Label: given(cmd, "label"), Q: query,
	})
	if err != nil {
		return err
	}
	rows := make([][]string, len(tickets))
	for i, t := range tickets {
		rows[i] = []string{t.Id, t.Status, string(t.Priority), string(t.Type), t.Title}
	}
	return a.table("tickets", []string{"ID", "STATUS", "PRIORITY", "TYPE", "TITLE"}, rows)
}

func (a *app) showTicket(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	// Before the ticket, whose answer --json prints. A daemon from before 0.10.0
	// that still runs doesn't know agents, and a ticket is worth seeing without.
	runs, _ := c.ListAgentRuns(cmd.Context(), api.ListAgentRunsParams{Ticket: &args[0]})
	waiting, _ := c.ListQuestions(cmd.Context(), api.ListQuestionsParams{Ticket: &args[0]})
	t, err := c.GetTicket(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	effort := string(t.Effort)
	if t.Effort == api.EffortNone {
		effort = ""
	}
	refined := ""
	if t.Refined {
		refined = "yes, with a spec that you approved"
	}
	return a.details(t.Description,
		[2]string{"ID", t.Id}, [2]string{"Title", t.Title}, [2]string{"Status", t.Status},
		[2]string{"Priority", string(t.Priority)}, [2]string{"Effort", effort}, [2]string{"Type", string(t.Type)},
		[2]string{"Source", t.Source}, [2]string{"Assignee", t.Assignee}, [2]string{"Labels", strings.Join(t.Labels, ", ")}, [2]string{"Refined", refined}, [2]string{"Agent", agentText(runs)}, [2]string{"Tokens", ticketTokens(runs)}, [2]string{"Waiting", waitingText(t.Id, waiting)},
		[2]string{"Created", localTime(t.CreatedAt)}, [2]string{"Updated", localTime(t.UpdatedAt)})
}

// ticketTokens says what all agents of a ticket used.
func ticketTokens(runs []api.AgentRun) string {
	for _, r := range client.CurrentRuns(runs) { // they are all of one ticket
		return client.TicketTokensText(r)
	}
	return ""
}

// agentText says which agent was started on a ticket, and how to see it.
func agentText(runs []api.AgentRun) string {
	var r api.AgentRun
	for _, r = range client.CurrentRuns(runs) { // they are all of one ticket
	}
	switch r.Status {
	case "":
		return ""
	case api.AgentRunStarted:
		did := "started"
		if r.Purpose == api.AgentRefine {
			did = "started to refine it"
		}
		how := strings.Join(slices.DeleteFunc([]string{agentkind.Title(string(r.Agent)), r.Model, r.Effort}, func(s string) bool { return s == "" }), " ")
		text := fmt.Sprintf("%s, %s %s", how, did, localTime(r.CreatedAt))
		if r.State != "" && (r.State != api.AgentUnknown || r.EndedAt != "") { // a daemon from before 0.15.0 doesn't say
			text += ", " + agentState(r)
		}
		if r.Error != "" {
			text += ": " + r.Error
		}
		if r.Command == "" {
			return text
		}
		return fmt.Sprintf("%s (%s)", r.Command, text)
	case api.AgentRunFailed:
		return fmt.Sprintf("not started (%s): %s", localTime(r.CreatedAt), r.Error)
	}
	return "being started"
}

func (a *app) createTicket(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err // before waiting for a description on stdin
	}
	in, err := a.ticketFields(cmd)
	if err != nil {
		return err
	}
	t, err := c.CreateTicket(cmd.Context(), api.TicketCreate{
		Project: args[0], Title: args[1], Description: in.Description, Type: in.Type, Status: in.Status,
		Priority: in.Priority, Effort: in.Effort, Source: in.Source, Assignee: in.Assignee, Labels: in.Labels,
	})
	if err != nil {
		return err
	}
	return a.say("Created %s in %s: %s", t.Id, t.Status, t.Title)
}

func (a *app) updateTicket(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	in, err := a.ticketFields(cmd)
	if err != nil {
		return err
	}
	in.Title = given(cmd, "title")
	if in == (api.TicketUpdate{}) {
		return &usageError{"nothing to change: use a flag for each field to change"}
	}
	t, err := c.UpdateTicket(cmd.Context(), args[0], in)
	if err != nil {
		return err
	}
	return a.say("Updated %s: %s", t.Id, t.Title)
}

func (a *app) moveTicket(cmd *cobra.Command, args []string) error {
	in := api.TicketMove{Status: args[1]}
	if cmd.Flags().Changed("position") {
		position, _ := cmd.Flags().GetInt("position")
		in.Position = &position
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	t, err := c.MoveTicket(cmd.Context(), args[0], in)
	if err != nil {
		return err
	}
	return a.say("Moved %s to %s", t.Id, t.Status)
}

func (a *app) deleteTicket(cmd *cobra.Command, args []string) error {
	yes, err := a.confirmed(cmd)
	if err != nil {
		return err
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	t, err := c.GetTicket(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	if !yes {
		if err := a.confirm(fmt.Sprintf("Delete %s: %s?", t.Id, t.Title)); err != nil {
			return err
		}
	}
	if err := c.DeleteTicket(cmd.Context(), t.Id); err != nil {
		return err
	}
	return a.say("Deleted %s: %s", t.Id, t.Title)
}
