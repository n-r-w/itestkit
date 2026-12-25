package itestkit

import "encoding/json/jsontext"

// caseFile is the strict JSONC fixture envelope.
type caseFile struct {
	// Name identifies the case within the load.
	Name string `json:"name"`
	// Labels tags the case for opt-in selection or skipping.
	Labels []string `json:"labels,omitzero"`
	// Description is an optional fixture summary.
	Description string `json:"description,omitempty"`
	// Steps is the ordered execution pipeline.
	Steps []stepFile `json:"steps"`
	// Assert preserves the distinction between omitted, null, and an object.
	Assert jsontext.Value `json:"assert,omitzero"`
}

// awaitRetryFile is a fully specified fixture retry policy except for the optional attempt cap.
type awaitRetryFile struct {
	// TimeoutMS is the observation budget.
	TimeoutMS int `json:"timeout_ms"`
	// IntervalMS is the delay between attempts.
	IntervalMS int `json:"interval_ms"`
	// MaxAttempts is raw so an explicit zero or null is not treated as omission.
	MaxAttempts jsontext.Value `json:"max_attempts,omitzero"`
}

// stepFile keeps the presence of optional step expectations and retry settings.
type stepFile struct {
	// ID names the response output.
	ID string `json:"id"`
	// Kind selects the role of the step.
	Kind StepKind `json:"kind"`
	// Handler selects a registered handler.
	Handler string `json:"handler"`
	// Request is the raw fixture payload.
	Request jsontext.Value `json:"request"`
	// Retry is a replacement retry policy, not a patch of defaults.
	Retry jsontext.Value `json:"retry,omitzero"`
	// Expect is the response expectation, which may be explicitly null.
	Expect jsontext.Value `json:"expect,omitzero"`
	// ExpectMode sets the response comparison mode.
	ExpectMode jsontext.Value `json:"expect_mode,omitzero"`
	// ExpectError is an alternative expected invocation error.
	ExpectError jsontext.Value `json:"expect_error,omitzero"`
}

// assertFileSection is the case-level expectation envelope.
type assertFileSection struct {
	// Code selects the expected status.
	Code string `json:"code"`
	// MessageContains checks a literal substring.
	MessageContains jsontext.Value `json:"message_contains,omitzero"`
	// Response is the optional JSON expectation, which may be explicitly null.
	Response jsontext.Value `json:"response,omitzero"`
	// ResponseFromStep overrides the default target.
	ResponseFromStep jsontext.Value `json:"response_from_step,omitzero"`
	// ResponseMode selects full or subset comparison.
	ResponseMode jsontext.Value `json:"response_mode,omitzero"`
}

// expectErrorFile describes a fixture-authored status and optional message substring.
type expectErrorFile struct {
	// Code is parsed by the configured status codec.
	Code string `json:"code"`
	// MessageContains restricts the error message when supplied.
	MessageContains jsontext.Value `json:"message_contains,omitzero"`
}
