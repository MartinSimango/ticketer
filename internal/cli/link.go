package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/link"
)

func (a *app) linkCommand() *cobra.Command {
	var dir string
	cmd := a.printsJSON(&cobra.Command{
		Use:   "link",
		Short: "Put this ticketer on your PATH",
		Long: "Put this ticketer on your PATH, with a symbolic link to it. Only a link to\n" +
			"Ticketer.app is ever replaced.",
		Args:              arguments(),
		ValidArgsFunction: completeArgs(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := linkSelf(cmd, dir)
			if err != nil {
				return err
			}
			return a.result(r, func(w io.Writer) { fmt.Fprintln(w, cleanText(r.Message)) })
		},
	})
	cmd.Flags().StringVar(&dir, "dir", "", "the `directory` for the link (default ~/.local/bin)")
	return cmd
}

func linkSelf(cmd *cobra.Command, dir string) (*link.Result, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("finding the home directory: %w", err)
		}
		dir = filepath.Join(home, ".local", "bin")
	}
	dataDir, err := config.DataDir()
	if err != nil {
		return nil, err
	}
	m, err := daemon.New(dataDir)
	if err != nil {
		return nil, err
	}
	if m.Temporary() {
		return nil, errors.New("this ticketer is a temporary file, or on a disk image. " +
			"Move Ticketer to the Applications folder first, and open it from there")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding the ticketer executable: %w", err)
	}
	return link.Install(exe, dir, link.LoginPath(cmd.Context()))
}
