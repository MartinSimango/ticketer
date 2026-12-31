package cli

import (
	"context"
	"fmt"
	"io"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) daemonCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "daemon", Short: "Run the server in the background"}
	for _, c := range []struct {
		name, short string
		run         func(context.Context, *daemon.Manager) error
	}{
		{"start", "Start the daemon, unless it is running", a.daemonStart},
		{"stop", "Stop the daemon", a.daemonStop},
		{"restart", "Stop the daemon and start it again", a.daemonRestart},
		{"status", "Show whether it is running; exits with 4 if it doesn't answer", a.daemonStatus},
		{"install", "Start the daemon now and at every login (macOS)", a.daemonInstall},
		{"uninstall", "Stop starting it at login (macOS)", a.daemonUninstall},
	} {
		sub := &cobra.Command{
			Use:   c.name,
			Short: c.short,
			Args:  arguments(),
			RunE: func(cmd *cobra.Command, _ []string) error {
				ctx, cancel := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
				defer cancel()
				dir, err := config.DataDir()
				if err != nil {
					return err
				}
				m, err := daemon.New(dir)
				if err != nil {
					return err
				}
				return c.run(ctx, m)
			},
		}
		switch c.name {
		case "start", "restart", "status":
			a.printsJSON(sub)
		}
		cmd.AddCommand(sub)
	}
	return cmd
}

// daemonJSON is what start, restart and status print with --json. The desktop
// app (src-tauri) reads it, and scripts can: add fields, but don't change them.
type daemonJSON struct {
	State     string     `json:"state"` // running, not_answering or stopped
	URL       string     `json:"url,omitempty"`
	PID       int        `json:"pid,omitempty"`
	Version   string     `json:"version,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	AtLogin   bool       `json:"at_login"`
	DataDir   string     `json:"data_dir"`
	LogPath   string     `json:"log_path"`
	// CLIVersion is the version of this executable, which start runs.
	CLIVersion string `json:"cli_version"`
	// Temporary is whether this executable is likely to disappear, as on a
	// disk image. A daemon shouldn't be started from it then.
	Temporary bool `json:"temporary"`
}

// daemonState is the state for --json.
func daemonState(s daemon.Status) string {
	switch {
	case s.Daemon == nil:
		return "stopped"
	case s.Health == nil:
		return "not_answering"
	}
	return "running"
}

// daemonResult prints the daemon's status with --json, and else what human
// writes.
func (a *app) daemonResult(m *daemon.Manager, s daemon.Status, human func(w io.Writer)) error {
	out := daemonJSON{
		State: daemonState(s), AtLogin: s.Installed, DataDir: s.DataDir, LogPath: s.LogPath,
		CLIVersion: a.version, Temporary: m.Temporary(),
	}
	if d := s.Daemon; d != nil {
		out.URL, out.PID, out.Version, out.StartedAt = d.URL, d.PID, d.Version, &d.StartedAt
	}
	return a.result(out, human)
}

// daemonRuns prints that the daemon runs, after a start.
func (a *app) daemonRuns(ctx context.Context, m *daemon.Manager, d *daemon.Instance, how string) error {
	s := daemon.Status{}
	if a.json || d.Version != a.version {
		var err error
		if s, err = m.Status(ctx); err != nil {
			return err
		}
	}
	return a.daemonResult(m, s, func(w io.Writer) {
		fmt.Fprintf(w, "Ticketer is %s at %s (pid %d)\n", how, d.URL, d.PID)
		a.versionHint(w, s)
	})
}

func (a *app) daemonStart(ctx context.Context, m *daemon.Manager) error {
	d, started, err := m.Start(ctx)
	if err != nil {
		return err
	}
	how := "running"
	if !started {
		how = "already running"
	}
	return a.daemonRuns(ctx, m, d, how)
}

func (a *app) daemonStop(ctx context.Context, m *daemon.Manager) error {
	d, err := m.Stop(ctx)
	if err != nil {
		return err
	}
	if d == nil {
		fmt.Fprintln(a.out, "Ticketer is not running")
	} else {
		fmt.Fprintf(a.out, "Stopped Ticketer (pid %d)\n", d.PID)
	}
	return nil
}

func (a *app) daemonRestart(ctx context.Context, m *daemon.Manager) error {
	d, err := m.Restart(ctx)
	if err != nil {
		return err
	}
	return a.daemonRuns(ctx, m, d, "running")
}

func (a *app) daemonStatus(ctx context.Context, m *daemon.Manager) error {
	s, err := m.Status(ctx)
	if err != nil {
		return err
	}
	state := "running"
	switch {
	case s.Daemon == nil:
		state = "stopped"
	case s.Health == nil:
		state = "not answering"
	case s.Health.Status != api.Ok:
		state = "running, but the database doesn't answer"
	}
	err = a.daemonResult(m, s, func(out io.Writer) {
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintf(w, "Status:\t%s\n", state)
		if d := s.Daemon; d != nil {
			fmt.Fprintf(w, "Address:\t%s\nPID:\t%d\nVersion:\t%s\nUptime:\t%s\n",
				d.URL, d.PID, d.Version, max(0, time.Since(d.StartedAt)).Round(time.Second))
		}
		login := "no"
		if s.Installed {
			login = "yes"
		}
		fmt.Fprintf(w, "At login:\t%s\nData:\t%s\nLog:\t%s\n", login, s.DataDir, s.LogPath)
		_ = w.Flush() // to a buffer
		a.versionHint(out, s)
	})
	if err != nil {
		return err
	}
	if s.Health == nil {
		return exitStatus(exitUnreachable)
	}
	return nil
}

func (a *app) daemonInstall(ctx context.Context, m *daemon.Manager) error {
	d, err := m.Install(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Ticketer now starts at login. It is running at %s (pid %d)\n", d.URL, d.PID)
	return nil
}

func (a *app) daemonUninstall(ctx context.Context, m *daemon.Manager) error {
	removed, err := m.Uninstall(ctx)
	if err != nil {
		return err
	}
	if removed {
		fmt.Fprintln(a.out, `Ticketer no longer starts at login, and was stopped. "ticketer daemon start" starts it`)
	} else {
		fmt.Fprintln(a.out, "Ticketer was not installed to start at login")
	}
	return nil
}
