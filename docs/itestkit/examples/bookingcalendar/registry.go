package bookingcalendar

import (
	"context"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/testcalendar"
)

// newRegistry builds the handler set used by the calendar example.
func newRegistry() itestkit.MapRegistry[*bookingClient] {
	return itestkit.NewMapRegistry(map[string]itestkit.Handler[*bookingClient]{
		"SeedData": itestkit.JSONHandler(func(
			ctx context.Context, client *bookingClient, request seedDataRequest,
		) (*seedDataResponse, error) {
			return client.SeedData(ctx, &request)
		}),
		"PlanExternalQuote":   planExternalQuoteHandler{},
		"CreateBookingQuote":  createBookingQuoteHandler{},
		"VerifyExternalQuote": verifyExternalQuoteHandler{},
	})
}

// harnessFactory creates an isolated client with an injectable now-provider.
type harnessFactory struct{}

var (
	_ itestkit.SuiteCaseHarnessFactory[struct{}, *bookingClient] = (*harnessFactory)(nil)
)

// NewCaseHarness creates a case-level harness from the suite context.
func (harnessFactory) NewCaseHarness(_ *testing.T, _ struct{}) *bookingClient {
	return newBookingClient(testcalendar.FixedNow)
}
