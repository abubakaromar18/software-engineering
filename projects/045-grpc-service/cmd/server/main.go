// Command server runs the inventory gRPC service.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/config"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/inventory"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/server"
)

// shutdownGrace is how long in-flight calls get to finish on SIGTERM before
// the remaining streams are cut.
const shutdownGrace = 10 * time.Second

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	lis, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	srv, healthSrv := server.New(cfg, inventory.NewStore(nil), log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(lis) }()
	log.Info("listening", slog.String("addr", lis.Addr().String()))

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	// Report NOT_SERVING first so load balancers stop routing here, then drain.
	log.Info("shutting down")
	healthSrv.Shutdown()
	drained := make(chan struct{})
	go func() { srv.GracefulStop(); close(drained) }()
	select {
	case <-drained:
	case <-time.After(shutdownGrace):
		log.Warn("grace period over, closing remaining streams")
		srv.Stop()
	}
	return nil
}
