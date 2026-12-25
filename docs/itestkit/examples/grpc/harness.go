package grpc

import (
	"context"
	"testing"

	itestkitbufconn "github.com/n-r-w/itestkit/grpc/v2/bufconn"
	"github.com/n-r-w/itestkit/v2"
	grpcpkg "google.golang.org/grpc"
	"google.golang.org/grpc/health/grpc_health_v1"
)

const bufConnSize = 1024 * 1024

// healthServer responds to health-check requests using a fixed status.
type healthServer struct {
	grpc_health_v1.UnimplementedHealthServer
	status grpc_health_v1.HealthCheckResponse_ServingStatus
}

// Check returns service status without additional dependencies.
func (server *healthServer) Check(
	_ context.Context,
	_ *grpc_health_v1.HealthCheckRequest,
) (*grpc_health_v1.HealthCheckResponse, error) {
	return &grpc_health_v1.HealthCheckResponse{Status: server.status}, nil
}

// grpcHarnessFactory creates a gRPC client over bufconn.
type grpcHarnessFactory struct{}

var (
	_ itestkit.SuiteCaseHarnessFactory[struct{}, grpc_health_v1.HealthClient] = (*grpcHarnessFactory)(nil)
)

// NewCaseHarness creates isolated state for one scenario.
func (grpcHarnessFactory) NewCaseHarness(t *testing.T, _ struct{}) grpc_health_v1.HealthClient {
	server := &healthServer{
		UnimplementedHealthServer: grpc_health_v1.UnimplementedHealthServer{},
		status:                    grpc_health_v1.HealthCheckResponse_SERVING,
	}

	client := itestkitbufconn.NewClient(
		t,
		func(grpcServer *grpcpkg.Server) {
			grpc_health_v1.RegisterHealthServer(grpcServer, server)
		},
		grpc_health_v1.NewHealthClient,
		itestkitbufconn.WithBufSize(bufConnSize),
	)

	return client
}
