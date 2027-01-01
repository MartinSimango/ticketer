package wire

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/logfile"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// The log takes up at most 40 MiB.
const (
	maxLogSize = 10 << 20
	oldLogs    = 3
)

// Run serves until SIGINT or SIGTERM. It returns the process exit code. A
// failure is explained on stderr, where `ticketer daemon start` looks for it.
func Run(version string) int {
	if err := run(version); err != nil {
		fmt.Fprintln(os.Stderr, "ticketer:", err)
		return 1
	}
	return 0
}

func run(version string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	if err := daemon.MoveData(); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	// Before anything else is opened: another daemon may be using it.
	lock, err := daemon.Acquire(*cfg, daemon.CommandServe, version)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()
	ctx, cancel = lock.Context(ctx)
	defer cancel()
	logs, err := logfile.Open(cfg.LogPath(), maxLogSize, oldLogs)
	if err != nil {
		return fmt.Errorf("can't write logs: %w", err)
	}
	defer func() { _ = logs.Close() }()
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	slog.SetDefault(slog.New(slog.NewMultiHandler(
		slog.NewJSONHandler(os.Stdout, opts),
		slog.NewJSONHandler(logs, opts),
	)))
	slog.Info("ticketer starting", "version", version, "pid", os.Getpid(), "dataDir", cfg.DataDir, "database", cfg.DatabasePath())

	if err := serve(ctx, *cfg, lock.Instance()); err != nil {
		slog.Error("ticketer failed", "error", err)
		return err
	}
	slog.Info("stopped")
	return nil
}

func serve(ctx context.Context, cfg config.Config, instance daemon.Instance) error {
	store, err := storage.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return fmt.Errorf("can't use the database: %w", err)
	}
	defer func() { _ = store.Close() }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	app := Wire(cfg, store, instance)
	if err := app.Events.Start(ctx); err != nil {
		return fmt.Errorf("can't deliver events: %w", err)
	}
	defer app.Events.Stop()
	if err := app.Webhooks.Start(ctx); err != nil {
		return fmt.Errorf("can't send webhooks: %w", err)
	}
	defer app.Webhooks.Stop()
	if err := app.Agents.Start(ctx); err != nil {
		return fmt.Errorf("can't start agents: %w", err)
	}
	defer app.Agents.Stop()
	app.Plugins.Start(ctx)
	defer app.Plugins.Stop()
	app.Automations.Start(ctx)
	defer app.Automations.Stop()
	go app.LogProblems(ctx)
	defer cancel() // all stop at the same time, also when the server failed
	return app.Server.Run(ctx)
}
