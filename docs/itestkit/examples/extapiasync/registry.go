package extapiasync

import (
	"testing"

	"github.com/n-r-w/itestkit/v2"
)

// newAsyncRegistry builds the full handler set for the extapiasync example.
func newAsyncRegistry() itestkit.MapRegistry[*asyncClient] {
	return itestkit.NewMapRegistry(map[string]itestkit.Handler[*asyncClient]{
		"SeedData":             seedDataHandler{},
		"PlanExternalCharge":   planExternalChargeHandler{},
		"SubmitOrder":          submitOrderHandler{},
		"AwaitExternalSync":    awaitExternalSyncHandler{},
		"VerifyExternalCharge": verifyExternalChargeHandler{},
		"GetOrder":             getOrderHandler{},
	})
}

// asyncHarnessFactory creates an isolated harness.
type asyncHarnessFactory struct{}

var (
	_ itestkit.SuiteCaseHarnessFactory[struct{}, *asyncClient] = (*asyncHarnessFactory)(nil)
)

// NewCaseHarness creates isolated state for one scenario.
func (asyncHarnessFactory) NewCaseHarness(_ *testing.T, _ struct{}) *asyncClient {
	return newAsyncClient()
}
