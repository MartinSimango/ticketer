package cli

import (
	"fmt"
	"os/exec"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/daemon"
)

func (a *app) openCommand() *cobra.Command {
	return a.usesAPI(&cobra.Command{
		Use:               "open",
		Short:             "Open the web UI in the browser",
		Args:              arguments(),
		ValidArgsFunction: completeArgs(),
		RunE:              a.open,
	})
}

func (a *app) open(cmd *cobra.Command, _ []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	h, err := c.Health(cmd.Context())
	if err != nil {
		return err
	}
	if h.Service != daemon.Service {
		return &client.Error{Code: client.CodeUnexpected, Message: "the program at " + c.URL() + " isn't Ticketer"}
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	if err := exec.CommandContext(cmd.Context(), opener, c.URL()).Run(); err != nil {
		return fmt.Errorf("can't open a browser (%w). The web UI is at %s", err, c.URL())
	}
	return a.say("Opened %s", c.URL())
}
