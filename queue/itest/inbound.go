package itest

import (
	"context"

	"github.com/n-r-w/itestkit/v2"
)

const (
	// PublishMessageHandlerName identifies the single-record publish step.
	PublishMessageHandlerName = "PublishMessage"
	// PublishBatchHandlerName identifies the ordered batch publish step.
	PublishBatchHandlerName = "PublishBatch"
)

// publishBatchRequest groups the records in fixture order.
type publishBatchRequest struct {
	// Records are the messages to publish in order.
	Records []PublishRequest `json:"records"`
}

// publishBatchResponse carries the ordered outcomes of a successful batch.
type publishBatchResponse struct {
	// Records have the same order as the requested messages.
	Records []PublishResult `json:"records"`
}

// NewInboundRegistry provides PublishMessage and PublishBatch. Batch fixtures
// send {"records":[...]} and receive ordered results in the same envelope.
func NewInboundRegistry[C InboundHarness]() itestkit.MapRegistry[C] {
	return itestkit.NewMapRegistry(map[string]itestkit.Handler[C]{
		PublishMessageHandlerName: itestkit.JSONHandler(publishMessage[C]),
		PublishBatchHandlerName:   itestkit.JSONHandler(publishBatch[C]),
	})
}

// publishMessage forwards one message to the case harness.
func publishMessage[C InboundHarness](ctx context.Context, harness C, request PublishRequest) (PublishResult, error) {
	return harness.PublishMessage(ctx, request)
}

// publishBatch forwards the records once and returns results only on full success.
func publishBatch[C InboundHarness](ctx context.Context, harness C, request publishBatchRequest,
) (publishBatchResponse, error) {
	results, err := harness.PublishBatch(ctx, request.Records)
	if err != nil {
		return publishBatchResponse{}, err
	}
	// Keep the response an array even when no records were published.
	if results == nil {
		results = []PublishResult{}
	}
	return publishBatchResponse{Records: results}, nil
}
