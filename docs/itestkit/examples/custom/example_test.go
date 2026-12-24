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

// TestItestkitExample shows a minimal itestkit run with one case.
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
	)
}
