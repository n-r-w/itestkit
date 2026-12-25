package queue

import (
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/queue/itest"
)

// newQueueRegistry builds handlers for the event-style queue example.
func newQueueRegistry() (itestkit.HandlerRegistry[*queueClient], error) {
	custom := itestkit.NewMapRegistry(map[string]itestkit.Handler[*queueClient]{
		"InitEnvironment":  initEnvironmentHandler{},
		"AwaitConsumption": awaitConsumptionHandler{},
		"VerifyOrder":      verifyOrderHandler{},
	})
	return itestkit.ComposeRegistries(itest.NewInboundRegistry[*queueClient](), custom)
}

// queueHarnessFactory creates an isolated case-level harness.
type queueHarnessFactory struct{}

var (
	_ itestkit.SuiteCaseHarnessFactory[struct{}, *queueClient] = (*queueHarnessFactory)(nil)
)

// NewCaseHarness creates isolated state for one scenario.
func (queueHarnessFactory) NewCaseHarness(_ *testing.T, _ struct{}) *queueClient {
	return newQueueClient()
}
