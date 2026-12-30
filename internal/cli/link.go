package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/link"
)

func (a *app) linkCommand() *cobra.Command {
	var dir string
	var remove bool
	cmd := a.printsJSON(&cobra.Command{
		Use:   "link",
		Short: "Put this ticketer on your PATH",
		Long: "Put this ticketer on your PATH, with a symbolic link to it. Only a link to\n" +
			"Ticketer.app is ever replaced. On Windows it adds the folder that this ticketer\n" +
			"is in to your PATH instead. --remove undoes it, and leaves everything else as it is.",
		Args:              arguments(),
		ValidArgsFunction: completeArgs(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if remove {
				r, err := unlinkSelf(dir)
				if err != nil {
					return err
				}
				return a.result(r, func(w io.Writer) { fmt.Fprintln(w, cleanText(r.Message)) })
			}
			r, err := linkSelf(cmd, dir)
			if err != nil {
				return err
			}
			return a.result(r, func(w io.Writer) { fmt.Fprintln(w, cleanText(r.Message)) })
		},
	})
	cmd.Flags().StringVar(&dir, "dir", "", "the `directory` for the link (default ~/.local/bin)")
	cmd.Flags().BoolVar(&remove, "remove", false, "take this ticketer off your PATH again")
	return cmd
}

func linkSelf(cmd *cobra.Command, dir string) (*link.Result, error) {
	dataDir, err := config.DataDir()
	if err != nil {
		return nil, err
	}
	m, err := daemon.New(dataDir)
	if err != nil {
		return nil, err
	}
	if m.Temporary() && runtime.GOOS == "windows" {
		return nil, errors.New("this ticketer is in a folder for temporary files. Move it to where it can stay first")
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

func unlinkSelf(dir string) (*link.Removal, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding the ticketer executable: %w", err)
	}
	return link.Remove(exe, dir)
}
