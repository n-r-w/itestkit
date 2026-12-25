package itest_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/queue/itest"
	"github.com/n-r-w/itestkit/v2/queue/probe"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// TestPlanOutboundHandler_Invoke checks decode+invoke for prepare preset.
func TestPlanOutboundHandler_Invoke(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	handler := itest.PlanOutboundHandler[*itest.MockOutboundHarness]{}
	harness := itest.NewMockOutboundHarness(ctrl)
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

	requestRaw := jsontext.Value(`{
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

	typedResponse, ok := response.(*itest.PlanOutboundResponse)
	require.True(t, ok)
	require.True(t, typedResponse.Planned)
	require.Equal(t, 1, typedResponse.ExpectedCount)
}

// TestAwaitOutboundHandler_Invoke checks the await check call via harness.
func TestAwaitOutboundHandler_Invoke(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	expectedResult := probe.CheckResult{MatchedCount: 2, ObservedMessages: nil, LastMismatchReason: ""}
	harness := itest.NewMockOutboundHarness(ctrl)
	handler := itest.AwaitOutboundHandler[*itest.MockOutboundHarness]{}
	ctx := t.Context()

	harness.EXPECT().AwaitOutbound(ctx).Times(1).Return(expectedResult, nil)

	request, err := handler.DecodeRequest(jsontext.Value(`{}`))
	require.NoError(t, err)

	response, err := handler.Invoke(ctx, harness, request)
	require.NoError(t, err)
	require.Equal(t, expectedResult, response)
}

// TestVerifyOutboundHandler_Invoke checks that outbound results reach assertions without rounding.
func TestVerifyOutboundHandler_Invoke(t *testing.T) {
	t.Parallel()

	// Arrange.
	harness := itest.NewMockOutboundHarness(gomock.NewController(t))
	result := probe.CheckResult{
		MatchedCount: 1,
		ObservedMessages: []probe.Message{{Topic: "orders", Offset: 9, Key: nil, Headers: nil,
			Payload: jsontext.Value(`{"id":9007199254740993,"rate":1.0}`)}},
		LastMismatchReason: "",
	}
	harness.EXPECT().VerifyOutbound(t.Context()).Times(1).Return(result, nil)

	// Act.
	normalized, err := invokeQueueFixture(t, itest.NewOutboundRegistry[*itest.MockOutboundHarness](), harness,
		itest.VerifyOutboundHandlerName, `{}`)

	// Assert.
	require.NoError(t, err)
	want := `{"matched_count":1,"last_mismatch_reason":"","observed_messages":[
		{"topic":"orders","offset":9,"payload":{"id":9007199254740993,"rate":1.0}}]}`
	requireQueueJSON(t, want, normalized)
}

// TestCleanupBrokerHandler_Invoke checks the cleanup check call via harness.
func TestCleanupBrokerHandler_Invoke(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	harness := itest.NewMockOutboundHarness(ctrl)
	handler := itest.CleanupBrokerHandler[*itest.MockOutboundHarness]{}
	ctx := t.Context()

	harness.EXPECT().CleanupBroker(ctx).Times(1).Return(nil)

	request, err := handler.DecodeRequest(jsontext.Value(`{}`))
	require.NoError(t, err)

	response, err := handler.Invoke(ctx, harness, request)
	require.NoError(t, err)

	typedResponse, ok := response.(*itest.CleanupBrokerResponse)
	require.True(t, ok)
	require.True(t, typedResponse.Cleaned)
}

// TestNewRegistry_IncludesPresetAndCustom checks preset discovery and custom handler resolution.
func TestNewRegistry_IncludesPresetAndCustom(t *testing.T) {
	t.Parallel()

	// Arrange.
	custom := customHandlerStub{}

	// Act.
	registry, err := itest.NewRegistry(map[string]itestkit.Handler[*itest.MockOutboundHarness]{
		"CustomAction": custom,
	})
	_, collision := itest.NewRegistry(map[string]itestkit.Handler[*itest.MockOutboundHarness]{
		itest.VerifyOutboundHandlerName: custom,
	})

	// Assert.
	require.NoError(t, err)
	require.Error(t, collision)
	supported := registry.Supported()
	require.Contains(t, supported, itest.PlanOutboundHandlerName)
	require.Contains(t, supported, itest.AwaitOutboundHandlerName)
	require.Contains(t, supported, itest.VerifyOutboundHandlerName)
	require.Contains(t, supported, itest.CleanupBrokerHandlerName)
	require.Contains(t, supported, "CustomAction")
	resolved, err := registry.Resolve("CustomAction")
	require.NoError(t, err)
	require.Equal(t, custom, resolved)
}

// TestInboundRegistry_Publish checks single and ordered batch publishing without broker positions.
func TestInboundRegistry_Publish(t *testing.T) {
	t.Parallel()

	// Arrange.
	harness := &memoryPublisher{MockOutboundHarness: itest.NewMockOutboundHarness(gomock.NewController(t)), published: nil}
	registry, err := itestkit.ComposeRegistries(
		itest.NewInboundRegistry[*memoryPublisher](), itest.NewOutboundRegistry[*memoryPublisher](),
	)
	require.NoError(t, err)
	harness.EXPECT().VerifyOutbound(t.Context()).Times(1).Return(probe.CheckResult{}, nil)

	// Act.
	single, singleErr := invokeQueueFixture(t, registry, harness, itest.PublishMessageHandlerName,
		`{"topic":"orders","key":"order","headers":{"source":"itest"},"payload":{"id":9007199254740993,"rate":1.0}}`)
	batch, batchErr := invokeQueueFixture(t, registry, harness, itest.PublishBatchHandlerName,
		`{"records":[{"topic":"second","raw_payload":"plain text"},{"topic":"third","payload":null}]}`)
	_, outboundErr := invokeQueueFixture(t, registry, harness, itest.VerifyOutboundHandlerName, `{}`)

	// Assert.
	require.NoError(t, singleErr)
	require.NoError(t, batchErr)
	require.NoError(t, outboundErr)
	requireQueueJSON(t, `{"topic":"orders"}`, single)
	requireQueueJSON(t, `{"records":[{"topic":"second"},{"topic":"third"}]}`, batch)
	require.Len(t, harness.published, 3)
	require.Equal(t, "order", *harness.published[0].Key)
	require.Equal(t, "itest", harness.published[0].Headers["source"])
	payload, err := itestkit.DecodeExpectedJSON(harness.published[0].Payload)
	require.NoError(t, err)
	requireQueueJSON(t, `{"id":9007199254740993,"rate":1.0}`, payload)
	require.Equal(t, "second", harness.published[1].Topic)
	require.Equal(t, "plain text", *harness.published[1].RawPayload)
	require.Nil(t, harness.published[1].Payload)
	require.Equal(t, "third", harness.published[2].Topic)
	require.Equal(t, "null", string(harness.published[2].Payload))
}

// TestInboundRegistry_RejectsMalformedRequests checks that invalid fixtures never reach the publisher.
func TestInboundRegistry_RejectsMalformedRequests(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, handler, raw string }{
		{name: "missing records", handler: itest.PublishBatchHandlerName, raw: `{}`},
		{name: "null records", handler: itest.PublishBatchHandlerName, raw: `{"records":null}`},
		{name: "null batch", handler: itest.PublishBatchHandlerName, raw: `null`},
		{name: "non-array records", handler: itest.PublishBatchHandlerName, raw: `{"records":{}}`},
		{name: "missing single topic", handler: itest.PublishMessageHandlerName, raw: `{"payload":null}`},
		{name: "empty single topic", handler: itest.PublishMessageHandlerName, raw: `{"topic":""}`},
		{name: "null single record", handler: itest.PublishMessageHandlerName, raw: `null`},
		{name: "missing second topic", handler: itest.PublishBatchHandlerName, raw: `{"records":[{"topic":"first"},{"payload":1}]}`},
		{name: "blank single topic", handler: itest.PublishMessageHandlerName, raw: `{"topic":" \t "}`},
		{name: "blank second topic", handler: itest.PublishBatchHandlerName, raw: `{"records":[{"topic":"first"},{"topic":" \t "}]}`},
		{name: "conflicting single bodies", handler: itest.PublishMessageHandlerName, raw: `{"topic":"first","payload":null,"raw_payload":""}`},
		{name: "conflicting second bodies", handler: itest.PublishBatchHandlerName, raw: `{"records":[{"topic":"first"},{"topic":"second","payload":null,"raw_payload":""}]}`},
		{name: "null second record", handler: itest.PublishBatchHandlerName, raw: `{"records":[{"topic":"first"},null]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange: no harness calls are allowed, not even for a valid first record.
			harness := itest.NewMockInboundHarness(gomock.NewController(t))
			registry := itest.NewInboundRegistry[*itest.MockInboundHarness]()
			handler, err := registry.Resolve(tc.handler)
			require.NoError(t, err)

			// Act
			request, decodeErr := handler.DecodeRequest(jsontext.Value(tc.raw))
			if decodeErr == nil {
				_, _ = handler.Invoke(t.Context(), harness, request)
			}

			// Assert
			require.Error(t, decodeErr)
		})
	}
}

// TestInboundRegistry_EmptyBatch accepts an explicit empty array and preserves the empty result envelope.
func TestInboundRegistry_EmptyBatch(t *testing.T) {
	t.Parallel()
	// Arrange
	harness := itest.NewMockInboundHarness(gomock.NewController(t))
	registry := itest.NewInboundRegistry[*itest.MockInboundHarness]()
	harness.EXPECT().PublishBatch(t.Context(), []itest.PublishRequest{}).Return(nil, nil)

	// Act
	result, err := invokeQueueFixture(t, registry, harness, itest.PublishBatchHandlerName, `{"records":[]}`)

	// Assert
	require.NoError(t, err)
	requireQueueJSON(t, `{"records":[]}`, result)
}

// TestInboundRegistry_OptionalPositions preserves a nonblank topic verbatim and includes zero positions.
func TestInboundRegistry_OptionalPositions(t *testing.T) {
	t.Parallel()

	// Arrange.
	harness := itest.NewMockInboundHarness(gomock.NewController(t))
	registry := itest.NewInboundRegistry[*itest.MockInboundHarness]()
	request := itest.PublishRequest{Topic: " orders ", Key: nil, Headers: nil, Payload: nil, RawPayload: nil}
	partition, offset := int32(0), int64(0)
	harness.EXPECT().PublishMessage(t.Context(), request).Times(1).Return(itest.PublishResult{
		Topic: " orders ", Partition: &partition, Offset: &offset, Metadata: nil,
	}, nil)

	// Act.
	result, err := invokeQueueFixture(t, registry, harness, itest.PublishMessageHandlerName, `{"topic":" orders "}`)

	// Assert.
	require.NoError(t, err)
	requireQueueJSON(t, `{"topic":" orders ","partition":0,"offset":0}`, result)
}

// TestInboundRegistry_PartialBatchError checks that a partial failure is propagated without replay.
func TestInboundRegistry_PartialBatchError(t *testing.T) {
	t.Parallel()

	// Arrange.
	harness := &memoryPublisher{}
	registry := itest.NewInboundRegistry[*memoryPublisher]()

	// Act.
	result, err := invokeQueueFixture(t, registry, harness, itest.PublishBatchHandlerName,
		`{"records":[{"topic":"first"},{"topic":"unavailable"},{"topic":"third"}]}`)

	// Assert.
	require.ErrorIs(t, err, errTopicUnavailable)
	require.Nil(t, result)
	require.Len(t, harness.published, 1)
	require.Equal(t, "first", harness.published[0].Topic)
}

// memoryPublisher stores successful publications in order without broker positions.
type memoryPublisher struct {
	*itest.MockOutboundHarness
	published []itest.PublishRequest
}

// Assert that both preset registries can use the same case harness.
var (
	_ itest.InboundHarness  = (*memoryPublisher)(nil)
	_ itest.OutboundHarness = (*memoryPublisher)(nil)
)

// errTopicUnavailable simulates an unavailable topic in the in-memory publisher.
var errTopicUnavailable = errors.New("topic unavailable")

// PublishMessage appends one message if its destination is available.
func (h *memoryPublisher) PublishMessage(_ context.Context, request itest.PublishRequest) (itest.PublishResult, error) {
	if request.Topic == "unavailable" {
		return itest.PublishResult{}, errTopicUnavailable
	}
	h.published = append(h.published, request)
	return itest.PublishResult{Topic: request.Topic, Partition: nil, Offset: nil, Metadata: nil}, nil
}

// PublishBatch publishes sequentially and stops at the first unavailable destination.
func (h *memoryPublisher) PublishBatch(ctx context.Context, requests []itest.PublishRequest) ([]itest.PublishResult, error) {
	results := make([]itest.PublishResult, 0, len(requests))
	for _, request := range requests {
		result, err := h.PublishMessage(ctx, request)
		if err != nil {
			return results, err
		}
		results = append(results, result)
	}
	return results, nil
}

// invokeQueueFixture executes a preset through its public handler contract.
func invokeQueueFixture[C any](
	t *testing.T, registry itestkit.HandlerRegistry[C], harness C, name, raw string,
) (any, error) {
	t.Helper()
	handler, err := registry.Resolve(name)
	if err != nil {
		return nil, err
	}
	request, err := handler.DecodeRequest(jsontext.Value(raw))
	require.NoError(t, err)
	response, err := handler.Invoke(t.Context(), harness, request)
	if err != nil {
		return nil, err
	}
	return handler.NormalizeResponse(response)
}

// requireQueueJSON compares the result without losing numeric precision.
func requireQueueJSON(t *testing.T, raw string, actual any) {
	t.Helper()
	want, err := itestkit.DecodeExpectedJSON(jsontext.Value(raw))
	require.NoError(t, err)
	require.NoError(t, itestkit.MatchExpectedJSON(want, actual, itestkit.MatchModeExact))
}

// customHandlerStub provides an identity handler for the registry test.
type customHandlerStub struct{}

// customHandlerContract checks that the stub implements the core handler interface.
var _ itestkit.Handler[*itest.MockOutboundHarness] = customHandlerStub{}

// DecodeRequest passes the request through unchanged.
func (customHandlerStub) DecodeRequest(raw jsontext.Value) (any, error) { return raw, nil }

// DecodeExpectedResponse passes the expected response through unchanged.
func (customHandlerStub) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	return raw, nil
}

// Invoke echoes the decoded request.
func (customHandlerStub) Invoke(_ context.Context, _ *itest.MockOutboundHarness, request any) (any, error) {
	return request, nil
}

// NormalizeResponse passes the response through unchanged.
func (customHandlerStub) NormalizeResponse(response any) (any, error) { return response, nil }
