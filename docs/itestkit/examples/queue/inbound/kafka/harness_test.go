//go:build integration

package kafkainbound

import (
	"context"
	"testing"

	"github.com/n-r-w/itestkit/queue/kafka/v2"
	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

// inboundHarnessFactory shares one broker and allocates an isolated harness for each case.
type inboundHarnessFactory struct{}

// The inbound factory owns both suite lifecycle and case setup.
var (
	_ itestkit.SuiteLifecycle[*kafka.Suite]                          = inboundHarnessFactory{}
	_ itestkit.SuiteCaseHarnessFactory[*kafka.Suite, *kafka.Harness] = inboundHarnessFactory{}
)

// SetupSuite starts the shared Kafka container.
func (inboundHarnessFactory) SetupSuite(t *testing.T) (*kafka.Suite, error) {
	return kafka.StartSuite(t.Context())
}

// TeardownSuite stops the shared Kafka container.
func (inboundHarnessFactory) TeardownSuite(t *testing.T, suite *kafka.Suite) error {
	return suite.Close(t.Context())
}

// NewCaseHarness allocates isolated topics and registers their client cleanup.
func (inboundHarnessFactory) NewCaseHarness(t *testing.T, suite *kafka.Suite) *kafka.Harness {
	harness, err := suite.NewHarness(t.Name())
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, harness.CleanupBroker(context.Background()))
	})
	return harness
}
