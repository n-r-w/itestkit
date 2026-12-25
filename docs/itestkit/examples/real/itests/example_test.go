package itests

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

// TestRealServiceIntegration runs integration JSONC cases for a realistic service structure.
func TestRealServiceIntegration(t *testing.T) {
	t.Parallel()

	codec := itestkitgrpc.StatusCodec{}
	// Arrange: load the embedded scenarios into the handler registry.
	cases, err := itestkit.LoadCases(casesFS, casesRootDir, newHandlerRegistry(), itestkit.WithStatusCodec(codec))
	require.NoError(t, err)

	// Act and assert: execute each scenario and check its fixture expectations.
	itestkit.RunCases(
		t,
		cases,
		itestkit.NoopLifecycle(),
		harnessFactory{},
		itestkit.WithErrorInspector(itestkitgrpc.ErrorInspector{}),
	)
}
