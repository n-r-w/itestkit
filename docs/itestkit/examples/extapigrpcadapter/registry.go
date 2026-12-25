package extapigrpcadapter

import (
	"context"

	itestkitgrpc "github.com/n-r-w/itestkit/grpc/v2"
	"github.com/n-r-w/itestkit/v2"
	"google.golang.org/grpc/health/grpc_health_v1"
)

// normalizedHealthResponse keeps only status for stable JSON assertions.
type normalizedHealthResponse struct {
	Status string `json:"status"`
}

// normalizeHealthResponse converts gRPC response to deterministic shape.
func normalizeHealthResponse(response *grpc_health_v1.HealthCheckResponse) (any, error) {
	return normalizedHealthResponse{Status: response.GetStatus().String()}, nil
}

// newHandlerRegistry returns handlers for adapter-style external calls.
func newHandlerRegistry() itestkit.HandlerRegistry[*adapterHarness] {
	return itestkitgrpc.NewRegistry(map[string]itestkitgrpc.HandlerSpec[*adapterHarness]{
		"CheckExternalThroughAdapter": itestkitgrpc.NewUnarySpec(
			"CheckExternalThroughAdapter",
			func(
				ctx context.Context,
				harness *adapterHarness,
				request *grpc_health_v1.HealthCheckRequest,
			) (*grpc_health_v1.HealthCheckResponse, error) {
				return harness.adapter.Check(ctx, request)
			},
			normalizeHealthResponse,
		),
	})
}
