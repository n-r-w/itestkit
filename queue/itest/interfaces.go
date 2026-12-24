// Package itest provides itestkit presets for inbound queue publishing and outbound checks.
package itest

//go:generate go tool mockgen -source=interfaces.go -destination=interfaces_mock_test.go -package=itest

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"

	"github.com/n-r-w/itestkit/v2/queue/probe"
)

// InboundHarness publishes fixture messages in the current case's broker namespace.
type InboundHarness interface {
	// PublishMessage publishes one message.
	PublishMessage(ctx context.Context, req PublishRequest) (PublishResult, error)
	// PublishBatch publishes in request order and reports any partial failure as an error.
	PublishBatch(ctx context.Context, reqs []PublishRequest) ([]PublishResult, error)
}

// PublishRequest describes a broker-neutral message to publish.
type PublishRequest struct {
	// Topic is the logical destination.
	Topic string `json:"topic"`
	// Key is an optional message key.
	Key *string `json:"key,omitzero"`
	// Headers are optional message attributes.
	Headers map[string]string `json:"headers,omitempty"`
	// Payload stores a JSON message without numeric conversion.
	Payload jsontext.Value `json:"payload,omitzero"`
	// RawPayload stores a literal message body instead of JSON.
	RawPayload *string `json:"raw_payload,omitzero"`
}

// Validate checks the broker-neutral publication contract.
func (r PublishRequest) Validate() error {
	if strings.TrimSpace(r.Topic) == "" {
		return errors.New("topic must be a non-empty string")
	}
	if len(r.Payload) > 0 && r.RawPayload != nil {
		return errors.New("payload and raw_payload are mutually exclusive")
	}
	return nil
}

// PublishResult identifies the published record without requiring broker-specific positions.
type PublishResult struct {
	// Topic is the logical destination.
	Topic string `json:"topic"`
	// Partition is present only when the broker provides one.
	Partition *int32 `json:"partition,omitzero"`
	// Offset is present only when the broker provides one.
	Offset *int64 `json:"offset,omitzero"`
	// Metadata carries optional broker-specific details.
	Metadata map[string]any `json:"metadata,omitempty"`
}

// OutboundHarness describes the minimum harness contract for outbound scenarios.
type OutboundHarness interface {
	// PlanOutbound saves expectations and activates the observation boundary for the current case.
	PlanOutbound(ctx context.Context, expectation probe.OutboundExpectation) error
	// AwaitOutbound performs an intermediate check of expectations in the await step.
	AwaitOutbound(ctx context.Context) (probe.CheckResult, error)
	// VerifyOutbound performs the final check of expectations in the verify step.
	VerifyOutbound(ctx context.Context) (probe.CheckResult, error)
	// CleanupBroker releases helper resources for the current case.
	CleanupBroker(ctx context.Context) error
}
