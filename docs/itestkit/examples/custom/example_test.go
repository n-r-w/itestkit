package custom

import (
	"embed"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

const casesRootDir = "cases"

//go:embed cases/*.jsonc
var casesFS embed.FS

// TestItestkitExample runs independent cases with a fresh client per case.
// In CI, go test -p 2 -parallel 2 ./custom caps this run at two active cases.
func TestItestkitExample(t *testing.T) {
	t.Parallel()

	// Arrange: load the embedded scenarios into the handler registry.
	cases, err := itestkit.LoadCases(casesFS, casesRootDir, newExampleRegistry())
	require.NoError(t, err)

	// Act and assert: execute each scenario and check its fixture expectations.
	itestkit.RunCases(
		t,
		cases,
		itestkit.NoopLifecycle(),
		exampleHarnessFactory{},
		itestkit.WithContinueOnFailure(),
		itestkit.WithParallelismLimit(8),
	)
}
