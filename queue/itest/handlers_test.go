package itest

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/queue/probe"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// TestPlanOutboundHandler_Invoke checks decode+invoke for prepare preset.
func TestPlanOutboundHandler_Invoke(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	handler := PlanOutboundHandler[*MockOutboundHarness]{}
	harness := NewMockOutboundHarness(ctrl)
	ctx := t.Context()

	plannedExpectation := probe.OutboundExpectation{
		Topic:         "",
		Key:           nil,
		Headers:       nil,
		HeadersMode:   "",
		ExpectedCount: 0,
		Payload:       nil,
		PayloadSubset: nil,
		Ordering:      "",
	}
	harness.EXPECT().PlanOutbound(ctx, gomock.Any()).Times(1).DoAndReturn(
		func(_ context.Context, expectation probe.OutboundExpectation) error {
			plannedExpectation = expectation
			return nil
		},
	)

	requestRaw := json.RawMessage(`{
		"topic":"orders",
		"expected_count":1,
		"payload":{"order_id":"order-100"}
	}`)

	request, err := handler.DecodeRequest(requestRaw)
	require.NoError(t, err)

	response, err := handler.Invoke(ctx, harness, request)
	require.NoError(t, err)
	require.Equal(t, "orders", plannedExpectation.Topic)
	require.Equal(t, 1, plannedExpectation.ExpectedCount)
	require.JSONEq(t, `{"order_id":"order-100"}`, string(plannedExpectation.Payload))

	typedResponse, ok := response.(*PlanOutboundResponse)
	require.True(t, ok)
	require.True(t, typedResponse.Planned)
	require.Equal(t, 1, typedResponse.ExpectedCount)
}

// TestAwaitOutboundHandler_Invoke checks the await check call via harness.
func TestAwaitOutboundHandler_Invoke(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	expectedResult := probe.CheckResult{MatchedCount: 2, ObservedMessages: nil, LastMismatchReason: ""}
	harness := NewMockOutboundHarness(ctrl)
	handler := AwaitOutboundHandler[*MockOutboundHarness]{}
	ctx := t.Context()

	harness.EXPECT().AwaitOutbound(ctx).Times(1).Return(expectedResult, nil)

	request, err := handler.DecodeRequest(json.RawMessage(`{}`))
	require.NoError(t, err)

	response, err := handler.Invoke(ctx, harness, request)
	require.NoError(t, err)
	require.Equal(t, expectedResult, response)
}

// TestVerifyOutboundHandler_Invoke verifies the verify call via harness.
func TestVerifyOutboundHandler_Invoke(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	expectedResult := probe.CheckResult{MatchedCount: 1, ObservedMessages: nil, LastMismatchReason: ""}
	harness := NewMockOutboundHarness(ctrl)
	handler := VerifyOutboundHandler[*MockOutboundHarness]{}
	ctx := t.Context()

	harness.EXPECT().VerifyOutbound(ctx).Times(1).Return(expectedResult, nil)

	request, err := handler.DecodeRequest(json.RawMessage(`{}`))
	require.NoError(t, err)

	response, err := handler.Invoke(ctx, harness, request)
	require.NoError(t, err)
	require.Equal(t, expectedResult, response)
}

// TestCleanupBrokerHandler_Invoke checks the cleanup check call via harness.
func TestCleanupBrokerHandler_Invoke(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	harness := NewMockOutboundHarness(ctrl)
	handler := CleanupBrokerHandler[*MockOutboundHarness]{}
	ctx := t.Context()

	harness.EXPECT().CleanupBroker(ctx).Times(1).Return(nil)

	request, err := handler.DecodeRequest(json.RawMessage(`{}`))
	require.NoError(t, err)

	response, err := handler.Invoke(ctx, harness, request)
	require.NoError(t, err)

	typedResponse, ok := response.(*CleanupBrokerResponse)
	require.True(t, ok)
	require.True(t, typedResponse.Cleaned)
}

// TestNewRegistry_IncludesPresetAndCustom checks preset discovery and custom handler resolution.
func TestNewRegistry_IncludesPresetAndCustom(t *testing.T) {
	t.Parallel()

	// Arrange.
	custom := customHandlerStub{}

	// Act.
	registry := NewRegistry(map[string]itestkit.Handler[*MockOutboundHarness]{
		"CustomAction": custom,
	})

	// Assert.
	supported := registry.Supported()
	require.Contains(t, supported, PlanOutboundHandlerName)
	require.Contains(t, supported, AwaitOutboundHandlerName)
	require.Contains(t, supported, VerifyOutboundHandlerName)
	require.Contains(t, supported, CleanupBrokerHandlerName)
	require.Contains(t, supported, "CustomAction")
	resolved, err := registry.Resolve("CustomAction")
	require.NoError(t, err)
	require.Equal(t, custom, resolved)
}

// customHandlerStub provides an identity handler for the registry test.
type customHandlerStub struct{}

// DecodeRequest passes the request through unchanged.
func (customHandlerStub) DecodeRequest(raw json.RawMessage) (any, error) { return raw, nil }

// DecodeExpectedResponse passes the expected response through unchanged.
func (customHandlerStub) DecodeExpectedResponse(raw json.RawMessage) (any, error) {
	return raw, nil
}

// Invoke echoes the decoded request.
func (customHandlerStub) Invoke(_ context.Context, _ *MockOutboundHarness, request any) (any, error) {
	return request, nil
}

// NormalizeResponse passes the response through unchanged.
func (customHandlerStub) NormalizeResponse(response any) (any, error) { return response, nil }
