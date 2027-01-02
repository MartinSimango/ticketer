// Package tui is the terminal UI: the board of a project, kept up to date
// while it is open. It uses the daemon through internal/client only.
package tui

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/MartinSimango/ticketer/internal/client"
)

// Run shows the UI until the user quits, or a signal ends it. Stdin and stdout
// must be a terminal, which is restored in every case.
func Run(ctx context.Context, c *client.Client) error {
	// Bubble Tea handles SIGINT and SIGTERM itself, but not these.
	ctx, cancel := signal.NotifyContext(ctx, syscall.SIGHUP, syscall.SIGQUIT)
	defer cancel()
	return run(ctx, newModel(ctx, c), func(send func(tea.Msg)) {
		go tick(ctx, send)
		watch(ctx, c.StreamEvents, send)
	})
}

// run runs model, and next to it follow, which sends it messages.
func run(ctx context.Context, model tea.Model, follow func(send func(tea.Msg))) error {
	options := []tea.ProgramOption{tea.WithContext(ctx)}
	if os.Getenv("NO_COLOR") != "" { // any value, but Bubble Tea wants a true one
		options = append(options, tea.WithColorProfile(colorprofile.ASCII))
	}
	var p *tea.Program
	// As a command, so that Bubble Tea restores the terminal if it panics.
	p = tea.NewProgram(starter{model, func() tea.Msg { follow(p.Send); return nil }}, options...)
	_, err := p.Run()
	if errors.Is(err, tea.ErrProgramPanic) {
		// The goroutine that panicked prints why only after it has restored the
		// terminal, and Bubble Tea doesn't wait for that. Exiting now could
		// lose it.
		time.Sleep(time.Second)
		return err
	}
	if errors.Is(err, tea.ErrInterrupted) || ctx.Err() != nil {
		return nil // asked to stop
	}
	return err
}

// starter adds a command to the start of a model.
type starter struct {
	tea.Model
	cmd tea.Cmd
}

func (s starter) Init() tea.Cmd { return tea.Batch(s.Model.Init(), s.cmd) }
