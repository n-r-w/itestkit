// Package grpc shows a minimal itestkit usage example with gRPC.
package grpc

import (
	itestkitgrpc "github.com/n-r-w/itestkit/grpc/v2"
	"github.com/n-r-w/itestkit/v2"
	"google.golang.org/grpc/health/grpc_health_v1"
)

// normalizedHealthResponse keeps only status for stable comparison.
type normalizedHealthResponse struct {
	Status string `json:"status"`
}

// normalizeHealthResponse converts a gRPC response to a compact form.
func normalizeHealthResponse(response *grpc_health_v1.HealthCheckResponse) (any, error) {
	return normalizedHealthResponse{Status: response.GetStatus().String()}, nil
}

// newHandlerRegistry builds gRPC handlers for the example.
func newHandlerRegistry() itestkit.HandlerRegistry[grpc_health_v1.HealthClient] {
	return itestkitgrpc.NewRegistry(map[string]itestkitgrpc.HandlerSpec[grpc_health_v1.HealthClient]{
		"Check": itestkitgrpc.NewUnaryClientSpec(
			"Check",
			func(client grpc_health_v1.HealthClient) grpc_health_v1.HealthClient { return client },
			grpc_health_v1.HealthClient.Check,
			normalizeHealthResponse,
		),
	})
}
