package extapisync

import (
	"testing"

	"github.com/n-r-w/itestkit/v2"
)

// newSyncRegistry builds the full handler set for the extapisync example.
func newSyncRegistry() itestkit.MapRegistry[*syncClient] {
	return itestkit.NewMapRegistry(map[string]itestkit.Handler[*syncClient]{
		"SeedData":             seedDataHandler{},
		"PlanExternalCharge":   planExternalChargeHandler{},
		"CreateOrder":          createOrderHandler{},
		"VerifyExternalCharge": verifyExternalChargeHandler{},
	})
}

// syncHarnessFactory creates an isolated harness for each case.
type syncHarnessFactory struct{}

var (
	_ itestkit.SuiteCaseHarnessFactory[struct{}, *syncClient] = (*syncHarnessFactory)(nil)
)

// NewCaseHarness creates isolated state for one scenario.
func (syncHarnessFactory) NewCaseHarness(_ *testing.T, _ struct{}) *syncClient {
	return newSyncClient()
}
