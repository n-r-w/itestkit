package itest

import (
	"context"
	"errors"
	"fmt"

	"github.com/n-r-w/itestkit/v2"
)

const (
	// PublishMessageHandlerName identifies the single-record publish step.
	PublishMessageHandlerName = "PublishMessage"
	// PublishBatchHandlerName identifies the ordered batch publish step.
	PublishBatchHandlerName = "PublishBatch"
)

// publishMessageRequest validates the fixture without changing the harness's request type.
type publishMessageRequest PublishRequest

// UnmarshalJSON strictly decodes and validates a single publication.
func (r *publishMessageRequest) UnmarshalJSON(raw []byte) error {
	var request PublishRequest
	if err := itestkit.DecodeStrictJSON(raw, &request); err != nil {
		return err
	}
	if err := validateTopic(request.Topic); err != nil {
		return err
	}
	*r = publishMessageRequest(request)
	return nil
}

// validateTopic requires a destination without imposing broker-specific naming rules.
func validateTopic(topic string) error {
	if topic == "" {
		return errors.New("topic must be a non-empty string")
	}
	return nil
}

// publishBatchRequest groups the records in fixture order.
type publishBatchRequest struct {
	// Records are the messages to publish in order.
	Records []PublishRequest `json:"records"`
}

// UnmarshalJSON rejects malformed records before any part of the batch can be published.
func (r *publishBatchRequest) UnmarshalJSON(raw []byte) error {
	type envelope publishBatchRequest
	var request envelope
	if err := itestkit.DecodeStrictJSON(raw, &request); err != nil {
		return err
	}
	if request.Records == nil {
		return errors.New("records must be an array; use [] for an empty batch")
	}
	for i, record := range request.Records {
		if err := validateTopic(record.Topic); err != nil {
			return fmt.Errorf("records[%d]: %w", i, err)
		}
	}
	*r = publishBatchRequest(request)
	return nil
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
func publishMessage[C InboundHarness](ctx context.Context, harness C, request publishMessageRequest,
) (PublishResult, error) {
	return harness.PublishMessage(ctx, PublishRequest(request))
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
