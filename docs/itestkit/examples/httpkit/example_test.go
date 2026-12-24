package httpkitexample

import (
	"embed"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

// casesRootDir is the directory containing the embedded scenarios.
const casesRootDir = "cases"

// casesFS holds the HTTP example scenarios.
//
//go:embed cases/*.jsonc
var casesFS embed.FS

// TestHTTPKitExample shows JSONC-driven calls to an in-process HTTP handler.
func TestHTTPKitExample(t *testing.T) {
	t.Parallel()

	// Arrange: load the embedded scenarios into the handler registry.
	registry, err := newRegistry()
	require.NoError(t, err)
	cases, err := itestkit.LoadCases(casesFS, casesRootDir, registry)
	require.NoError(t, err)

	// Act and assert: execute each scenario and check its fixture expectations.
	itestkit.RunCases(
		t,
		cases,
		itestkit.NoopLifecycle(),
		harnessFactory{},
	)
}
