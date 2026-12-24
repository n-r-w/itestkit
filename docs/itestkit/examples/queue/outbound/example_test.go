//go:build integration

package kafkaoutbound

import (
	"embed"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

const casesRootDir = "cases"

//go:embed cases/*.jsonc
var casesFS embed.FS

// TestKafkaOutboundExample demonstrates outbound prepare/action/await/verify/cleanup flow.
func TestKafkaOutboundExample(t *testing.T) {
	t.Parallel()

	codec := outboundStatusCodec{}
	// Arrange: load the embedded scenarios into the handler registry.
	registry, err := newRegistry()
	require.NoError(t, err)
	cases, err := itestkit.LoadCases(casesFS, casesRootDir, registry, itestkit.WithStatusCodec(codec))
	require.NoError(t, err)

	itests := outboundHarnessFactory{}
	// Act and assert: execute each scenario and check its fixture expectations.
	itestkit.RunCases(
		t,
		cases,
		itests,
		itests,
		itestkit.WithErrorInspector(outboundErrorInspector{}),
	)
}
