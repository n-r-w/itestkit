// Package probe contains a transport-agnostic contract and a matcher for checking outbound messages.
package probe

import "encoding/json/jsontext"

// HeadersMode defines the message header comparison strategy.
type HeadersMode string

const (
	// HeadersModeExact requires a complete match of the set of headers.
	HeadersModeExact HeadersMode = "exact"
	// HeadersModeSubset requires only the expected subset of headers to match.
	HeadersModeSubset HeadersMode = "subset"
)

// Ordering defines the message order checking mode.
type Ordering string

const (
	// OrderingStrict requires strict order and the absence of unnecessary messages in the topic.
	OrderingStrict Ordering = "strict"
	// OrderingAny ignores the order of messages and only considers the number of matches.
	OrderingAny Ordering = "any"
)

// Message represents the broker's observable message in transport-agnostic form.
type Message struct {
	Topic string `json:"topic"`
	// Key is nil when the message has no key.
	Key     *string           `json:"key,omitzero"`
	Headers map[string]string `json:"headers,omitempty"`
	// Payload stores the observed JSON without numeric conversion.
	Payload jsontext.Value `json:"payload,omitzero"`
	Offset  int64          `json:"offset"`
}

// OutboundExpectation describes the expectations contract for checking an outgoing publication.
type OutboundExpectation struct {
	Topic string `json:"topic"`
	// Key restricts matching when set, including when set to an empty string.
	Key           *string           `json:"key,omitzero"`
	Headers       map[string]string `json:"headers,omitempty"`
	HeadersMode   HeadersMode       `json:"headers_mode,omitempty"`
	ExpectedCount int               `json:"expected_count"`
	// Payload matches an exact JSON value, including explicit null.
	Payload jsontext.Value `json:"payload,omitzero"`
	// PayloadSubset matches a structural subset of a JSON object.
	PayloadSubset jsontext.Value `json:"payload_subset,omitzero"`
	Ordering      Ordering       `json:"ordering,omitempty"`
}

// CheckResult contains the result of comparing the observed messages with the expectations contract.
type CheckResult struct {
	MatchedCount       int       `json:"matched_count"`
	ObservedMessages   []Message `json:"observed_messages"`
	LastMismatchReason string    `json:"last_mismatch_reason"`
}
