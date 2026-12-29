package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/tui"
)

func (a *app) tuiCommand() *cobra.Command {
	return a.usesAPI(&cobra.Command{
		Use:               "tui",
		Short:             "Show the board in the terminal",
		Long:              "Show the board in the terminal, and change tickets with the keyboard. Press ? in it\nfor the keys.",
		Args:              arguments(),
		ValidArgsFunction: completeArgs(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !a.inTerminal || !a.outTerminal || os.Getenv("TERM") == "dumb" {
				return &usageError{"the terminal UI needs a terminal. In scripts, use the other commands"}
			}
			c, err := a.running(cmd)
			if err != nil {
				return err
			}
			return tui.Run(cmd.Context(), c)
		},
	})
}
