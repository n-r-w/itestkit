//go:build integration

package kafkaoutbound

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/n-r-w/itestkit/v2"
)

// sendOrderEventRequest describes action step request for outbound event publishing.
type sendOrderEventRequest struct {
	Topic   string            `json:"topic"`
	OrderID string            `json:"order_id"`
	Status  string            `json:"status"`
	Headers map[string]string `json:"headers"`
}

// sendOrderEventResponse reports publish status and resolved topic.
type sendOrderEventResponse struct {
	Published bool   `json:"published"`
	Topic     string `json:"topic"`
	OrderID   string `json:"order_id"`
}

// sendOrderEventHandler binds action step with domain publish operation.
type sendOrderEventHandler struct{}

var _ itestkit.Handler[*outboundHarness] = (*sendOrderEventHandler)(nil)

// DecodeRequest decodes action step request.
func (sendOrderEventHandler) DecodeRequest(raw jsontext.Value) (any, error) {
	request := &sendOrderEventRequest{Topic: "", OrderID: "", Status: "", Headers: nil}
	if err := itestkit.DecodeStrictJSON(raw, request); err != nil {
		return nil, fmt.Errorf("decode SendOrderEvent request: %w", err)
	}
	if request.Topic == "" {
		return nil, errors.New("field topic is required")
	}
	if request.OrderID == "" {
		return nil, errors.New("field order_id is required")
	}
	if request.Status == "" {
		return nil, errors.New("field status is required")
	}

	return request, nil
}

// DecodeExpectedResponse decodes expected action response.
func (sendOrderEventHandler) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	response := &sendOrderEventResponse{Published: false, Topic: "", OrderID: ""}
	if err := itestkit.DecodeStrictJSON(raw, response); err != nil {
		return nil, fmt.Errorf("decode SendOrderEvent response: %w", err)
	}

	return response, nil
}

// Invoke publishes outbound event through Kafka harness.
func (sendOrderEventHandler) Invoke(ctx context.Context, harness *outboundHarness, request any) (any, error) {
	typedRequest, ok := request.(*sendOrderEventRequest)
	if !ok {
		return nil, fmt.Errorf("SendOrderEvent received invalid request type: %T", request)
	}

	payload := map[string]any{
		"event":    "created",
		"order_id": typedRequest.OrderID,
		"status":   typedRequest.Status,
	}
	if err := harness.PublishJSON(ctx, typedRequest.Topic, nil, typedRequest.Headers, payload); err != nil {
		return nil, err
	}

	return &sendOrderEventResponse{
		Published: true,
		Topic:     harness.ResolveTopic(typedRequest.Topic),
		OrderID:   typedRequest.OrderID,
	}, nil
}

// NormalizeResponse returns action response unchanged.
func (sendOrderEventHandler) NormalizeResponse(response any) (any, error) {
	return response, nil
}
