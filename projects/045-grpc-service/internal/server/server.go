// Package server wires the gRPC server together: interceptor chain, inventory
// service, health checks and reflection. cmd/server and the integration tests
// share it, so the tests exercise exactly what production runs.
package server

import (
	"log/slog"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"

	inventoryv1 "github.com/abubakaromar18/software-engineering/projects/045-grpc-service/gen/inventory/v1"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/config"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/interceptor"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/inventory"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/service"
)

// publicPrefixes are methods callable without a token.
var publicPrefixes = []string{
	"/grpc.health.v1.Health/",
	"/grpc.reflection.", // lets grpcurl discover the API; drop in production if undesired
}

// New builds a ready-to-serve gRPC server and the health server that controls
// its reported status.
//
// Interceptor order matters. Outermost first:
//
//	request id → logging → recovery → auth → deadline → handler
//
// Request ids come first so every later log line carries one; logging wraps
// recovery so a recovered panic is still logged as an Internal error; auth
// runs before the deadline so rejected calls cost nothing.
func New(cfg config.Config, store *inventory.Store, log *slog.Logger) (*grpc.Server, *health.Server) {
	auth := interceptor.NewAuthenticator(cfg.Tokens, publicPrefixes...)

	srv := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			interceptor.UnaryRequestID(),
			interceptor.UnaryLogging(log),
			interceptor.UnaryRecovery(log),
			auth.Unary(),
			interceptor.UnaryDeadline(cfg.DefaultTimeout, cfg.MaxTimeout),
		),
		grpc.ChainStreamInterceptor(
			interceptor.StreamRequestID(),
			interceptor.StreamLogging(log),
			interceptor.StreamRecovery(log),
			auth.Stream(),
		),
		// Long-lived WatchStock streams sit idle between events; pings keep
		// NATs and load balancers from silently dropping them.
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: 2 * time.Minute, Timeout: 20 * time.Second}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 30 * time.Second, PermitWithoutStream: true}),
	)

	inventoryv1.RegisterInventoryServiceServer(srv, service.New(store, cfg.WatchBuffer))

	healthSrv := health.NewServer()
	healthSrv.SetServingStatus(inventoryv1.InventoryService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(srv, healthSrv)

	reflection.Register(srv)
	return srv, healthSrv
}
