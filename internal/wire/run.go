package wire

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/logfile"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// The log takes up at most 40 MiB.
const (
	maxLogSize = 10 << 20
	oldLogs    = 3
)

// Run loads the configuration and serves until SIGINT or SIGTERM. It returns
// the process exit code.
func Run(version string) int {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		return 1
	}
	logs, err := logfile.Open(cfg.LogPath(), maxLogSize, oldLogs)
	if err != nil {
		slog.Error("can't write logs", "error", err)
		return 1
	}
	defer func() { _ = logs.Close() }()
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	slog.SetDefault(slog.New(slog.NewMultiHandler(
		slog.NewJSONHandler(os.Stdout, opts),
		slog.NewJSONHandler(logs, opts),
	)))
	slog.Info("ticketer starting", "version", version, "dataDir", cfg.DataDir, "database", cfg.DatabasePath())

	store, err := storage.Open(ctx, cfg.DatabasePath())
	if err != nil {
		slog.Error("can't use the database", "error", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	app := Wire(*cfg, store)
	if err := app.Events.Start(ctx); err != nil {
		slog.Error("can't deliver events", "error", err)
		return 1
	}
	err = app.Server.Run(ctx)
	app.Events.Stop()
	if err != nil {
		slog.Error("server failed", "error", err)
		return 1
	}
	slog.Info("stopped")
	return 0
}
