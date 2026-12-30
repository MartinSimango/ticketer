//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.5.1 -config cfg.yaml ../../api/spec.yaml

// Package server runs the daemon's HTTP server.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"time"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/server/middleware"
)

const shutdownTimeout = 5 * time.Second

// maxBody is ample for a ticket with a long description.
const maxBody = 5 << 20

// Server serves the API on the loopback interface.
type Server struct {
	addr   string
	http   *http.Server
	unused unusedConns
}

// New builds a server around the route handler.
func New(routes http.Handler, cfg config.Config) *Server {
	stack := middleware.Chain(
		middleware.RequestID,
		middleware.Logging,
		middleware.Recoverer,
		middleware.Guard(cfg.Port, cfg.AllowedOrigins),
		middleware.Body(maxBody),
	)
	s := &Server{
		// Loopback only: the API has no authentication.
		addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port)),
		http: &http.Server{
			Handler:           stack(routes),
			ReadHeaderTimeout: 10 * time.Second,
		},
	}
	s.http.ConnState = s.unused.track
	return s
}

// What Windows says instead of EADDRINUSE; the second one if the other program
// wants the port for itself alone, or if Windows does.
const (
	wsaEADDRINUSE = syscall.Errno(10048)
	wsaEACCES     = syscall.Errno(10013)
)

// Run serves until ctx is done, then lets requests in progress finish.
func (s *Server) Run(ctx context.Context) error {
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", s.addr)
	if errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, wsaEADDRINUSE) || errors.Is(err, wsaEACCES) {
		return fmt.Errorf("another program is using %s. Stop it, or choose another port with TICKETER_PORT or in the settings (%w)", s.addr, err)
	}
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "listening", "url", "http://"+l.Addr().String())

	served := make(chan error, 1)
	go func() { served <- s.http.Serve(l) }()

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	s.unused.close()
	if err := s.http.Shutdown(stopCtx); err != nil {
		_ = s.http.Close()
		return err
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
