package grpc

import (
	"context"
	"embed"
	"testing"

	"github.com/n-r-w/itestkit/grpc/v2/bufconn"
	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
	grpcpkg "google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/types/dynamicpb"
)

// grpcCases contains the fixtures executed by the real core loader and runner.
//
//go:embed testdata/*/*.jsonc
var grpcCases embed.FS

// caseHarnessFactory supplies a per-case harness without a separate suite context.
type caseHarnessFactory[C any] func(*testing.T) C

// caseHarnessFactoryCheck verifies the case factory contract.
var _ itestkit.SuiteCaseHarnessFactory[struct{}, any] = caseHarnessFactory[any](nil)

// NewCaseHarness creates the harness for one fixture.
func (f caseHarnessFactory[C]) NewCaseHarness(t *testing.T, _ struct{}) C {
	t.Helper()
	return f(t)
}

// TestUnarySpecs_RunCases exercises inferred unary specs across the real core engine and bufconn.
func TestUnarySpecs_RunCases(t *testing.T) {
	t.Parallel()

	// Arrange.
	check := NewUnarySpec("Check", func(
		ctx context.Context,
		client healthpb.HealthClient,
		req *healthpb.HealthCheckRequest,
	) (*healthpb.HealthCheckResponse, error) {
		return client.Check(ctx, req)
	}, nil)
	extract := func(client healthpb.HealthClient) healthpb.HealthClient { return client }
	clientCheck := NewUnaryClientSpec("ClientCheck", extract, healthpb.HealthClient.Check, nil)
	limitedCheck := NewUnaryClientSpec(
		"LimitedCheck", extract, healthpb.HealthClient.Check, nil, grpcpkg.MaxCallRecvMsgSize(1),
	)
	registry := NewRegistry(map[string]HandlerSpec[healthpb.HealthClient]{
		"Check": check, "ClientCheck": clientCheck, "LimitedCheck": limitedCheck,
	})
	factory := caseHarnessFactory[healthpb.HealthClient](func(t *testing.T) healthpb.HealthClient {
		t.Helper()
		return bufconn.NewClient(t, func(s *grpcpkg.Server) {
			healthpb.RegisterHealthServer(s, health.NewServer())
		}, healthpb.NewHealthClient)
	})
	// Assert the inferred specs can be resolved before running the fixture.
	for _, name := range registry.Supported() {
		_, err := registry.Resolve(name)
		require.NoError(t, err)
	}

	// Act and assert: fixture expectations check both RPC results and consumed invocation errors.
	cases, err := itestkit.LoadCases(grpcCases, "testdata/health", registry, itestkit.WithStatusCodec(StatusCodec{}))
	require.NoError(t, err)
	itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), factory, itestkit.WithErrorInspector(ErrorInspector{}))
}

// TestGoogleDateExpectationMatrix verifies the six core expectation paths using real protobuf JSON decoding.
func TestGoogleDateExpectationMatrix(t *testing.T) {
	t.Parallel()

	// Arrange.
	desc := buildGoogleDateFixtureDescriptor(t)
	newEvent := func() *dynamicpb.Message { return dynamicpb.NewMessage(desc) }
	spec := NewHandlerSpec(
		"Event", newEvent, newEvent,
		func(_ context.Context, _ struct{}, event *dynamicpb.Message) (*dynamicpb.Message, error) {
			return event, nil
		}, nil,
	)
	spec.DecodeRequestJSON = DecodeProtoJSONWithGoogleDateStrings
	spec.DecodeExpectedResponseJSON = DecodeProtoJSONWithGoogleDateStrings
	registry := NewRegistry(map[string]HandlerSpec[struct{}]{"Event": spec})
	factory := caseHarnessFactory[struct{}](func(*testing.T) struct{} { return struct{}{} })

	// Act and assert: exact fixtures include date shorthand; partial fixtures compare the canonical object.
	cases, err := itestkit.LoadCases(grpcCases, "testdata/date", registry, itestkit.WithStatusCodec(StatusCodec{}))
	require.NoError(t, err)
	itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), factory)
}
