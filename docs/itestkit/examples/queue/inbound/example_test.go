package queue

import (
	"embed"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

const casesRootDir = "cases"

//go:embed cases/*.jsonc
var casesFS embed.FS

// TestQueueExample shows a publish -> await -> verify pipeline with broker and DB simulation.
func TestQueueExample(t *testing.T) {
	t.Parallel()

	// Arrange: load the embedded scenarios into the handler registry.
	registry, err := newQueueRegistry()
	require.NoError(t, err)
	cases, err := itestkit.LoadCases(casesFS, casesRootDir, registry)
	require.NoError(t, err)

	// Act and assert: execute each scenario and check its fixture expectations.
	itestkit.RunCases(
		t,
		cases,
		itestkit.NoopLifecycle(),
		queueHarnessFactory{},
	)
}
