package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"text/tabwriter"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/importer"
)

const importUsage = `Copy the projects and tickets of the old app into an empty Ticketer database.
The old database is only read, and the old app can stay open.

Usage: ticketer import [--from <path>] [--dry-run]

Flags:
`

func runImport(args []string) int {
	flags := flag.NewFlagSet("import", flag.ContinueOnError)
	from := flags.String("from", "", "the old `database` (default: the one the old app uses)")
	dryRun := flags.Bool("dry-run", false, "check the import and show the counts, but write nothing")
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), importUsage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "unexpected argument %q\n\n", flags.Arg(0))
		flags.Usage()
		return 2
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if err := importData(ctx, *from, *dryRun); err != nil {
		fmt.Fprintln(os.Stderr, "ticketer import:", err)
		return 1
	}
	return 0
}

func importData(ctx context.Context, from string, dryRun bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if from == "" {
		from, err = importer.DefaultSource(cfg.DataDir)
	} else {
		from, err = filepath.Abs(from)
	}
	if err != nil {
		return err
	}
	if !dryRun {
		// The daemon must be the only writer to its database.
		lock, err := daemon.Acquire(*cfg, daemon.CommandImport, Version)
		if err != nil {
			return err
		}
		defer func() { _ = lock.Release() }()
	}
	fmt.Printf("Source: %s\nTarget: %s\n\n", from, cfg.DatabasePath())
	res, err := importer.Run(ctx, importer.Options{From: from, To: cfg.DatabasePath(), DryRun: dryRun})
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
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
	fmt.Printf("\n%s %d project(s) and %d ticket(s).\n", done, res.Projects, res.Tickets)
	return nil
}
