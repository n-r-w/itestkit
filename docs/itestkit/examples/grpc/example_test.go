package grpc

import (
	"embed"
	"testing"

	testkitgrpc "github.com/n-r-w/itestkit/grpc/v2"
	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

const casesRootDir = "cases"

//go:embed cases/*.jsonc
var casesFS embed.FS

// TestGRPCExample shows a minimal itestkit/grpc run with one case.
func TestGRPCExample(t *testing.T) {
	t.Parallel()

	codec := testkitgrpc.StatusCodec{}
	// Arrange: load the embedded scenarios into the handler registry.
	cases, err := itestkit.LoadCases(casesFS, casesRootDir, newHandlerRegistry(), itestkit.WithStatusCodec(codec))
	require.NoError(t, err)

	// Act and assert: execute each scenario and check its fixture expectations.
	itestkit.RunCases(
		t,
		cases,
		itestkit.NoopLifecycle(),
		grpcHarnessFactory{},
		itestkit.WithErrorInspector(testkitgrpc.ErrorInspector{}),
		itestkit.WithContinueOnFailure(),
	)
}
