package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	c, err := a.running(cmd)
	if err != nil {
		return err
	}
	opener := []string{"xdg-open"}
	switch runtime.GOOS {
	case "darwin":
		opener = []string{"open"}
	case "windows":
		opener = []string{filepath.Join(os.Getenv("SystemRoot"), "System32", "rundll32.exe"), "url.dll,FileProtocolHandler"}
	}
	if err := exec.CommandContext(cmd.Context(), opener[0], append(opener[1:], c.URL())...).Run(); err != nil {
		return fmt.Errorf("can't open a browser (%w). The web UI is at %s", err, c.URL())
	}
	return a.say("Opened %s", c.URL())
}

// running returns a client for the server to use, which is sure to answer.
func (a *app) running(cmd *cobra.Command) (*client.Client, error) {
	c, err := a.client(cmd)
	if err != nil {
		return nil, err
	}
	h, err := c.Health(cmd.Context())
	if err != nil {
		return nil, err
	}
	if h.Service != daemon.Service {
		return nil, &client.Error{Code: client.CodeUnexpected, Message: "the program at " + c.URL() + " isn't Ticketer"}
	}
	return c, nil
}
