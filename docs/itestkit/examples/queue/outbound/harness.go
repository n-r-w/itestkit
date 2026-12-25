//go:build integration

package kafkaoutbound

import (
	"testing"

	"github.com/n-r-w/itestkit/queue/kafka/v2"
	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/queue/itest"
	"github.com/stretchr/testify/require"
)

// outboundHarness extends the Kafka helper with domain-specific action behavior.
type outboundHarness struct {
	*kafka.Harness
}

// outboundContract checks that the embedded Kafka helper supplies outbound operations.
var _ itest.OutboundHarness = (*outboundHarness)(nil)

// outboundHarnessFactory starts Kafka suite once and creates case-level harnesses.
type outboundHarnessFactory struct{}

// outboundFactoryContracts check the suite and case lifecycle integrations.
var (
	_ itestkit.SuiteLifecycle[*kafka.Suite]                            = (*outboundHarnessFactory)(nil)
	_ itestkit.SuiteCaseHarnessFactory[*kafka.Suite, *outboundHarness] = (*outboundHarnessFactory)(nil)
)

// SetupSuite starts one Kafka container for the whole case suite.
func (outboundHarnessFactory) SetupSuite(t *testing.T) (*kafka.Suite, error) {
	return kafka.StartSuite(t.Context())
}

// TeardownSuite stops Kafka container after all cases are completed.
func (outboundHarnessFactory) TeardownSuite(t *testing.T, suite *kafka.Suite) error {
	if suite == nil {
		return nil
	}
	return suite.Close(t.Context())
}

// NewCaseHarness creates case-level harness for the current case.
func (outboundHarnessFactory) NewCaseHarness(t *testing.T, suite *kafka.Suite) *outboundHarness {
	harness, err := suite.NewHarness(t.Name())
	require.NoError(t, err)
	return &outboundHarness{Harness: harness}
}
