package bookingcalendar

import (
	"context"
	"encoding/json/jsontext"
	"fmt"

	"github.com/n-r-w/itestkit/v2"
)

// planExternalQuoteHandler binds the prepare step to external pricing expectations.
type planExternalQuoteHandler struct{}

var _ itestkit.Handler[*bookingClient] = (*planExternalQuoteHandler)(nil)

// DecodeRequest decodes expected outbound payload and stubbed response.
func (planExternalQuoteHandler) DecodeRequest(raw jsontext.Value) (any, error) {
	request := &planExternalQuoteRequest{
		ExpectedRequest: externalQuoteRequest{
			HotelID:      "",
			CheckInDate:  "",
			CheckOutDate: "",
			RequestedAt:  "",
		},
		StubResponse: externalQuoteResponse{RateID: "", ExpiresAt: ""},
	}
	if err := itestkit.DecodeStrictJSON(raw, request); err != nil {
		return nil, fmt.Errorf("decode PlanExternalQuote request: %w", err)
	}

	return request, nil
}

// DecodeExpectedResponse decodes the planning confirmation for the prepare step.
func (planExternalQuoteHandler) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	response := &planExternalQuoteResponse{Planned: false}
	if len(raw) == 0 {
		return response, nil
	}
	if err := itestkit.DecodeStrictJSON(raw, response); err != nil {
		return nil, fmt.Errorf("decode PlanExternalQuote response: %w", err)
	}

	return response, nil
}

// Invoke stores external pricing expectations inside case state.
func (planExternalQuoteHandler) Invoke(ctx context.Context, client *bookingClient, request any) (any, error) {
	typedRequest, ok := request.(*planExternalQuoteRequest)
	if !ok {
		return nil, fmt.Errorf("PlanExternalQuote received invalid request type: %T", request)
	}

	return client.PlanExternalQuote(ctx, typedRequest)
}

// NormalizeResponse returns planning response unchanged.
func (planExternalQuoteHandler) NormalizeResponse(response any) (any, error) {
	return response, nil
}

// createBookingQuoteHandler binds the action step to the booking quote API.
type createBookingQuoteHandler struct{}

var _ itestkit.Handler[*bookingClient] = (*createBookingQuoteHandler)(nil)

// DecodeRequest decodes action-step input for CreateBookingQuote.
func (createBookingQuoteHandler) DecodeRequest(raw jsontext.Value) (any, error) {
	request := &createBookingQuoteRequest{BookingID: ""}
	if err := itestkit.DecodeStrictJSON(raw, request); err != nil {
		return nil, fmt.Errorf("decode CreateBookingQuote request: %w", err)
	}

	return request, nil
}

// DecodeExpectedResponse decodes expected action response for assert.response.
func (createBookingQuoteHandler) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	response := &createBookingQuoteResponse{
		BookingID:        "",
		HotelID:          "",
		CheckInDate:      "",
		CheckOutDate:     "",
		Nights:           0,
		DaysUntilCheckIn: 0,
		RateID:           "",
		QuoteExpiresAt:   "",
	}
	if len(raw) == 0 {
		return response, nil
	}
	if err := itestkit.DecodeStrictJSON(raw, response); err != nil {
		return nil, fmt.Errorf("decode CreateBookingQuote response: %w", err)
	}

	return response, nil
}

// Invoke executes the example booking quote API call.
func (createBookingQuoteHandler) Invoke(ctx context.Context, client *bookingClient, request any) (any, error) {
	typedRequest, ok := request.(*createBookingQuoteRequest)
	if !ok {
		return nil, fmt.Errorf("CreateBookingQuote received invalid request type: %T", request)
	}

	return client.CreateBookingQuote(ctx, typedRequest)
}

// NormalizeResponse returns action response unchanged.
func (createBookingQuoteHandler) NormalizeResponse(response any) (any, error) {
	return response, nil
}

// verifyExternalQuoteHandler binds the verify step to outbound call inspection.
type verifyExternalQuoteHandler struct{}

var _ itestkit.Handler[*bookingClient] = (*verifyExternalQuoteHandler)(nil)

// DecodeRequest decodes which booking should have triggered the external pricing request.
func (verifyExternalQuoteHandler) DecodeRequest(raw jsontext.Value) (any, error) {
	request := &verifyExternalQuoteRequest{BookingID: ""}
	if err := itestkit.DecodeStrictJSON(raw, request); err != nil {
		return nil, fmt.Errorf("decode VerifyExternalQuote request: %w", err)
	}

	return request, nil
}

// DecodeExpectedResponse decodes expected verify-step response.
func (verifyExternalQuoteHandler) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	response := &verifyExternalQuoteResponse{
		Called:     false,
		CallsCount: 0,
		LastRequest: externalQuoteRequest{
			HotelID:      "",
			CheckInDate:  "",
			CheckOutDate: "",
			RequestedAt:  "",
		},
	}
	if len(raw) == 0 {
		return response, nil
	}
	if err := itestkit.DecodeStrictJSON(raw, response); err != nil {
		return nil, fmt.Errorf("decode VerifyExternalQuote response: %w", err)
	}

	return response, nil
}

// Invoke verifies outbound-call fact and payload.
func (verifyExternalQuoteHandler) Invoke(ctx context.Context, client *bookingClient, request any) (any, error) {
	typedRequest, ok := request.(*verifyExternalQuoteRequest)
	if !ok {
		return nil, fmt.Errorf("VerifyExternalQuote received invalid request type: %T", request)
	}

	return client.VerifyExternalQuote(ctx, typedRequest)
}

// NormalizeResponse returns verify response unchanged.
func (verifyExternalQuoteHandler) NormalizeResponse(response any) (any, error) {
	return response, nil
}
