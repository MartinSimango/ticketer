package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

const daemonUsage = `Run the server in the background.

Usage: ticketer daemon <command>

Commands:
  start       Start the daemon, unless it is running
  stop        Stop the daemon
  restart     Stop the daemon and start it again
  status      Show whether it is running; exits with 4 if it doesn't answer
  install     Start the daemon now and at every login (macOS)
  uninstall   Stop starting it at login (macOS)
`

// exitUnreachable is the exit status when there is no daemon to talk to.
const exitUnreachable = 4

// errUnreachable is for a status that was printed already.
var errUnreachable = errors.New("the daemon doesn't answer")

func runDaemon(args []string) int {
	commands := map[string]func(context.Context, *daemon.Manager) error{
		"start": daemonStart, "stop": daemonStop, "restart": daemonRestart, "status": daemonStatus,
		"install": daemonInstall, "uninstall": daemonUninstall,
	}
	if len(args) == 1 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Print(daemonUsage)
		return 0
	}
	if len(args) != 1 || commands[args[0]] == nil {
		if len(args) > 0 && commands[args[0]] == nil {
			fmt.Fprintf(os.Stderr, "unknown command %q\n\n", "daemon "+args[0])
		}
		fmt.Fprint(os.Stderr, daemonUsage)
		return 2
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	dir, err := config.DataDir()
	var m *daemon.Manager
	if err == nil {
		m, err = daemon.New(dir)
	}
	if err == nil {
		err = commands[args[0]](ctx, m)
	}
	if errors.Is(err, errUnreachable) {
		return exitUnreachable
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ticketer:", err)
		return 1
	}
	return 0
}

func daemonStart(ctx context.Context, m *daemon.Manager) error {
	d, started, err := m.Start(ctx)
	if err != nil {
		return err
	}
	if started {
		fmt.Printf("Ticketer is running at %s (pid %d)\n", d.URL, d.PID)
	} else {
		fmt.Printf("Ticketer is already running at %s (pid %d)\n", d.URL, d.PID)
	}
	return nil
}

func daemonStop(ctx context.Context, m *daemon.Manager) error {
	d, err := m.Stop(ctx)
	if err != nil {
		return err
	}
	if d == nil {
		fmt.Println("Ticketer is not running")
	} else {
		fmt.Printf("Stopped Ticketer (pid %d)\n", d.PID)
	}
	return nil
}

func daemonRestart(ctx context.Context, m *daemon.Manager) error {
	d, err := m.Restart(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("Ticketer is running at %s (pid %d)\n", d.URL, d.PID)
	return nil
}

func daemonStatus(ctx context.Context, m *daemon.Manager) error {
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
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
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
	if err := w.Flush(); err != nil {
		return err
	}
	if s.Health == nil {
		return errUnreachable
	}
	return nil
}

func daemonInstall(ctx context.Context, m *daemon.Manager) error {
	d, err := m.Install(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("Ticketer now starts at login. It is running at %s (pid %d)\n", d.URL, d.PID)
	return nil
}

func daemonUninstall(ctx context.Context, m *daemon.Manager) error {
	removed, err := m.Uninstall(ctx)
	if err != nil {
		return err
	}
	if removed {
		fmt.Println(`Ticketer no longer starts at login, and was stopped. "ticketer daemon start" starts it`)
	} else {
		fmt.Println("Ticketer was not installed to start at login")
	}
	return nil
}
