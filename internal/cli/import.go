package cli

import (
	"context"
	"fmt"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/importer"
)

func (a *app) importCommand() *cobra.Command {
	var from string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Copy the data of the old Ticketer app",
		Long: "Copy the projects and tickets of the old Ticketer app, which kept them in\n" +
			"tickets.db, into an empty database. The old database is only read, and the old\n" +
			"app can stay open.",
		Args: arguments(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer cancel()
			return a.importData(ctx, from, dryRun)
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "the old `database` (default: the one the old app uses)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "check the import and show the counts, but write nothing")
	return cmd
}

// importFlags lets import's flags have one dash, as they could before Cobra.
func importFlags(args []string) []string {
	if len(args) == 0 || args[0] != "import" {
		return args
	}
	args = slices.Clone(args)
	for i, arg := range args {
		if name, _, _ := strings.Cut(arg, "="); name == "-from" || name == "-dry-run" {
			args[i] = "-" + arg
		}
	}
	return args
}

func (a *app) importData(ctx context.Context, from string, dryRun bool) error {
	if !dryRun {
		if err := daemon.MoveData(); err != nil {
			return err
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if from == "" {
		var dir string
		if dir, err = config.NodeAppDir(); err != nil {
			return err
		}
		from, err = importer.DefaultSource(dir)
	} else {
		from, err = filepath.Abs(from)
	}
	if err != nil {
		return err
	}
	if !dryRun {
		// The daemon must be the only writer to its database.
		lock, err := daemon.Acquire(*cfg, daemon.CommandImport, a.version)
		if err != nil {
			return err
		}
		defer func() { _ = lock.Release() }()
	}
	fmt.Fprintf(a.out, "Source: %s\nTarget: %s\n\n", from, cfg.DatabasePath())
	res, err := importer.Run(ctx, importer.Options{From: from, To: cfg.DatabasePath(), DryRun: dryRun})
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PROJECT\tSTATUS\tSOURCE\tTARGET")
	for _, c := range res.Counts {
		fmt.Fprintf(w, "%s\t%s\t%d\t%d\n", c.Project, c.Status, c.Source, c.Target)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	done := "Imported"
	if dryRun {
		done = "Dry run, nothing written. Would import"
	}
	fmt.Fprintf(a.out, "\n%s %d project(s) and %d ticket(s).\n", done, res.Projects, res.Tickets)
	return nil
}
