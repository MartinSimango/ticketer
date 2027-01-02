package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) questionsCommand() *cobra.Command {
	questions := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "questions",
		Short: "List what agents wait for you to answer or approve",
		Long: "List what agents wait for you to answer or approve: their questions about\n" +
			"tickets, and the specs that they propose. \"ticketer ticket answer\" answers them.",
		Example:           "  ticketer questions --project WEB",
		Args:              arguments(),
		ValidArgsFunction: completeArgs(),
		RunE:              a.listQuestions,
	}))
	questions.Flags().String("project", "", "only this `project`")
	completeFlag(questions, "project", a.completeProject)
	return questions
}

func (a *app) answerCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "answer <ticket>",
		Short: "Answer what agents asked about a ticket",
		Long: "Answer what agents asked about a ticket, one question after the other, and\n" +
			"approve the spec that they proposed or say what is wrong with it. Each answer is\n" +
			"saved at once, and Ctrl+D stops. This needs a terminal.",
		Args:              arguments("ticket"),
		ValidArgsFunction: completeArgs(a.completeTicket),
		RunE:              a.answerQuestions,
	}
}

func (a *app) listQuestions(cmd *cobra.Command, _ []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	waiting, err := c.ListQuestions(cmd.Context(), api.ListQuestionsParams{Project: given(cmd, "project")})
	if err != nil {
		return err
	}
	var rows [][]string
	for _, q := range waiting.Questions {
		rows = append(rows, []string{q.Ticket, q.TicketTitle, q.Question})
	}
	for _, s := range waiting.Specs {
		rows = append(rows, []string{s.Ticket, s.TicketTitle, "A spec to approve"})
	}
	return a.table("open questions", []string{"TICKET", "TITLE", "WAITING"}, rows)
}

// waitingText says what of a ticket waits for the user, and how to answer.
func waitingText(ticket string, w api.Waiting) string {
	var what []string
	switch n := len(w.Questions); n {
	case 0:
	case 1:
		what = append(what, "1 question")
	default:
		what = append(what, fmt.Sprintf("%d questions", n))
	}
	if len(w.Specs) > 0 {
		what = append(what, "a spec to approve")
	}
	if len(what) == 0 {
		return ""
	}
	return fmt.Sprintf("ticketer ticket answer %s (%s)", ticket, strings.Join(what, ", "))
}

func (a *app) answerQuestions(cmd *cobra.Command, args []string) error {
	if !a.interactive {
		return &usageError{"there is no terminal to ask you on"}
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	waiting, err := c.ListQuestions(cmd.Context(), api.ListQuestionsParams{Ticket: &args[0]})
	if err != nil {
		return err
	}
	if len(waiting.Questions)+len(waiting.Specs) == 0 {
		return a.say("Nothing about %s waits for you", args[0])
	}
	err = a.answerEach(cmd, c, waiting)
	if errors.Is(err, io.EOF) { // Ctrl+D
		fmt.Fprintln(a.errOut)
	} else if err != nil {
		return err
	}
	if waiting, err = c.ListQuestions(cmd.Context(), api.ListQuestionsParams{Ticket: &args[0]}); err != nil {
		return err
	}
	if left := waitingText(args[0], waiting); left != "" {
		return a.say("Still waiting: %s", left)
	}
	return a.say("Nothing about %s waits for you any more", args[0])
}

// answerEach asks the user everything that waits. It ends with io.EOF if they
// don't want to go on.
func (a *app) answerEach(cmd *cobra.Command, c *client.Client, waiting api.Waiting) error {
	in := bufio.NewReader(a.in) // one for all, as it may read ahead
	ask := func(prompt string) (string, error) {
		fmt.Fprintf(a.errOut, "%s ", prompt)
		line, err := in.ReadString('\n')
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(line), nil
	}
	for i, q := range waiting.Questions {
		fmt.Fprintf(a.errOut, "%s %s, question %d of %d\n\n%s\n\n", q.Ticket, cleanLine(q.TicketTitle), i+1, len(waiting.Questions), cleanText(q.Question))
		for n, choice := range q.Choices {
			fmt.Fprintf(a.errOut, "  %d. %s\n", n+1, cleanLine(choice))
		}
		how := []string{"Your answer"}
		if len(q.Choices) > 0 {
			how = append(how, "or a number")
		}
		if q.Suggestion != "" {
			fmt.Fprintf(a.errOut, "  Suggested: %s\n", cleanText(q.Suggestion))
			how = append(how, "Enter for the suggested one", "- to answer later")
		} else {
			how = append(how, "Enter to answer later")
		}
		answer, err := ask(strings.Join(how, ", ") + ":")
		if err != nil {
			return err
		}
		if answer == "" {
			answer = q.Suggestion
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(q.Choices) {
			answer = q.Choices[n-1]
		}
		if answer != "" && answer != "-" {
			if _, err := c.AnswerQuestions(cmd.Context(), q.Ticket, api.Answer{Question: q.Id, Answer: answer}); err != nil {
				return err
			}
		}
		fmt.Fprintln(a.errOut)
	}
	for _, s := range waiting.Specs {
		fmt.Fprintf(a.errOut, "%s %s, the proposed spec\n\n%s\n\n", s.Ticket, cleanLine(s.TicketTitle), cleanText(s.Text))
		if s.Tokens.Input+s.Tokens.Output > 0 {
			fmt.Fprintf(a.errOut, "Tokens used to refine it: %s\n\n", client.TokensText(s.Tokens))
		}
		answer, err := ask("Add it to the ticket? [y/N]")
		if err != nil {
			return err
		}
		if answer = strings.ToLower(answer); answer == "y" || answer == "yes" {
			t, err := c.ApproveSpec(cmd.Context(), s.Ticket, api.SpecApprove{Spec: s.Id})
			if err != nil {
				return err
			}
			fmt.Fprintf(a.errOut, "Added. %s is in %s\n", t.Id, t.Status)
			continue
		}
		feedback, err := ask("What should be different? Enter to decide later:")
		if err != nil {
			return err
		}
		if feedback != "" {
			if _, err := c.RejectSpec(cmd.Context(), s.Ticket, api.SpecReject{Spec: s.Id, Feedback: feedback}); err != nil {
				return err
			}
		}
	}
	return nil
}
