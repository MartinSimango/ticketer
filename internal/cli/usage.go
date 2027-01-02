package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/agentkind"
	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) usageCommand() *cobra.Command {
	return a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "usage <project>",
		Short: "Show how many tokens the agents of a project used",
		Long: "Show how many tokens the agents of a project used this day and month, and for\n" +
			"which tickets. TOTAL is new input and output, without what came from a cache.\n" +
			"Only agents that Ticketer started are counted. Gemini, Copilot and Cursor don't\n" +
			"tell what they use.",
		Example:           "  ticketer usage WEB",
		Args:              arguments("project"),
		ValidArgsFunction: completeArgs(a.completeProject),
		RunE:              a.showUsage,
	}))
}

func (a *app) showUsage(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	usage, err := c.ProjectUsage(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	return a.print(func(w io.Writer) {
		rows := [][]string{{"THIS", "TOTAL", "NEW INPUT", "OUTPUT", "CACHED", ""}}
		for _, u := range usage.Windows {
			rows = append(rows, append([]string{string(u.Window)}, tokenCells(u.Tokens)...))
		}
		writeRows(w, rows)
		if len(usage.Tickets) == 0 {
			return
		}
		rows = [][]string{{"TICKET", "AGENT", "TOTAL", "NEW INPUT", "OUTPUT", "CACHED", ""}}
		for _, u := range usage.Tickets {
			rows = append(rows, append([]string{u.Ticket, agentkind.Title(string(u.Agent))}, tokenCells(u.Tokens)...))
		}
		fmt.Fprintln(w)
		writeRows(w, rows)
	})
}

// tokenCells are the numbers, and what is missing in them.
func tokenCells(t api.Tokens) []string {
	note := ""
	if !t.Counted {
		if t == (api.Tokens{}) {
			return []string{"", "", "", "", "not counted"}
		}
		note = "and more that wasn't counted"
	}
	return []string{client.Thousands(t.Input + t.Output), client.Thousands(t.Input), client.Thousands(t.Output), client.Thousands(t.Cached), note}
}
