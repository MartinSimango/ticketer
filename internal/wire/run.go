package wire

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/MartinSimango/ticketer/internal/config"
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
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))
	slog.Info("ticketer starting", "version", version, "dataDir", cfg.DataDir)

	if err := Wire(*cfg).Server.Run(ctx); err != nil {
		slog.Error("server failed", "error", err)
		return 1
	}
	slog.Info("stopped")
	return 0
}
