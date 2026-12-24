package extapiasync

import (
	"embed"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

const casesRootDir = "cases"

//go:embed cases/*.jsonc
var casesFS embed.FS

// TestExternalAPIAsyncExample shows an action -> await -> verify async pipeline for an external API.
func TestExternalAPIAsyncExample(t *testing.T) {
	t.Parallel()

	// Arrange: load the embedded scenarios into the handler registry.
	cases, err := itestkit.LoadCases(casesFS, casesRootDir, newAsyncRegistry())
	require.NoError(t, err)

	// Act and assert: execute each scenario and check its fixture expectations.
	itestkit.RunCases(
		t,
		cases,
		itestkit.NoopLifecycle(),
		asyncHarnessFactory{},
	)
}
