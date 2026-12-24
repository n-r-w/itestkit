//go:build integration

package kafkainbound

import (
	"context"
	"embed"
	"testing"

	"github.com/n-r-w/itestkit/queue/kafka/v2"
	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/queue/itest"
	"github.com/stretchr/testify/require"
)

// inboundCases contains the Kafka-only inbound fixtures.
//
//go:embed cases/*.jsonc
var inboundCases embed.FS

// TestKafkaInboundExample verifies the broker acknowledgment for a fixture-published record.
func TestKafkaInboundExample(t *testing.T) {
	t.Parallel()

	// Arrange: add topic provisioning to the broker-neutral publish handlers.
	provision := itestkit.NewMapRegistry(map[string]itestkit.Handler[*kafka.Harness]{
		"EnsureTopic": itestkit.JSONHandler(ensureTopic),
	})
	registry, err := itestkit.ComposeRegistries(itest.NewInboundRegistry[*kafka.Harness](), provision)
	require.NoError(t, err)
	cases, err := itestkit.LoadCases(inboundCases, "cases", registry)
	require.NoError(t, err)

	// Act and assert: run the publish scenario against a real broker.
	harnesses := inboundHarnessFactory{}
	itestkit.RunCases(t, cases, harnesses, harnesses)
}

// ensureTopic provisions a logical topic and returns the mapping an application consumer would use.
func ensureTopic(ctx context.Context, harness *kafka.Harness, topic string) (map[string]string, error) {
	return harness.EnsureTopics(ctx, topic)
}
