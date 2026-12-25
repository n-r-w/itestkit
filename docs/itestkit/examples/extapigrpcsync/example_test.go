package extapigrpcsync

import (
	"embed"
	"testing"

	itestkitgrpc "github.com/n-r-w/itestkit/grpc/v2"
	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

const casesRootDir = "cases"

//go:embed cases/*.jsonc
var casesFS embed.FS

// TestExternalAPIGRPCSyncExample shows end-to-end cases in "inbound API + outbound gRPC mock" style.
//
// The test does not replace the runner and does not do manual checks:
// all expectations and asserts are read from JSONC, as in real itestkit usage.
func TestExternalAPIGRPCSyncExample(t *testing.T) {
	t.Parallel()

	codec := itestkitgrpc.StatusCodec{}
	// Arrange: load the embedded scenarios into the handler registry.
	cases, err := itestkit.LoadCases(casesFS, casesRootDir, newGRPCSyncRegistry(), itestkit.WithStatusCodec(codec))
	require.NoError(t, err)

	// Act and assert: execute each scenario and check its fixture expectations.
	itestkit.RunCases(
		t,
		cases,
		itestkit.NoopLifecycle(),
		grpcSyncHarnessFactory{},
		itestkit.WithErrorInspector(itestkitgrpc.ErrorInspector{}),
	)
}
