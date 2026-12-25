package itestkit

//go:generate go tool mockgen -source=interfaces.go -destination=interfaces_mock_test.go -package=itestkit

import (
	"context"
	"encoding/json/jsontext"
	"io/fs"
	"testing"
)

// CaseSource describes a source for reading a tree of cases and files.
type CaseSource interface {
	ReadDir(name string) ([]fs.DirEntry, error)
	ReadFile(name string) ([]byte, error)
}

// Handler is responsible for decoding the payload, calling the handler and normalizing the response.
type Handler[C any] interface {
	// DecodeRequest converts the raw JSON of the request to the type expected by the handler.
	DecodeRequest(raw jsontext.Value) (any, error)
	// DecodeExpectedResponse converts the raw JSON of the response to the type expected by the comparison.
	DecodeExpectedResponse(raw jsontext.Value) (any, error)
	// Invoke invokes a handler with a prepared request.
	Invoke(ctx context.Context, client C, request any) (any, error)
	// NormalizeResponse brings a response into a JSON-compatible form for comparison.
	// Preserve fields consumed by templates, placing derived data in separate fields.
	NormalizeResponse(response any) (any, error)
}

// StepKindValidator is an optional interface implemented by handlers that restrict which step kinds may invoke them.
type StepKindValidator interface {
	ValidateStepKind(kind StepKind) error
}

// validateHandlerStepKind applies the handler's optional role restriction at either entry point.
func validateHandlerStepKind[C any](handler Handler[C], stepKind StepKind) error {
	if validator, ok := handler.(StepKindValidator); ok {
		return validator.ValidateStepKind(stepKind)
	}
	return nil
}

// HandlerRegistry resolves handlers by name and reports supported names.
type HandlerRegistry[C any] interface {
	// Resolve returns a handler by name.
	Resolve(name string) (Handler[C], error)
	// Supported returns a list of supported handler names.
	Supported() []string
}

// SuiteLifecycle manages the life cycle of a suite environment.
type SuiteLifecycle[SC any] interface {
	// SetupSuite prepares the suite environment once per set of cases.
	SetupSuite(t *testing.T) (SC, error)
	// TeardownSuite releases the suite environment after the set of cases is completed.
	TeardownSuite(t *testing.T, suiteContext SC) error
}

// SuiteCaseHarnessFactory creates a per-case harness based on the suite context.
type SuiteCaseHarnessFactory[SC any, C any] interface {
	// NewCaseHarness creates a case-level harness using the prepared suite context.
	NewCaseHarness(t *testing.T, suiteContext SC) C
}

// StatusCodec validates fixture statuses and identifies the canonical success status.
type StatusCodec interface {
	// Parse converts a fixture code to its canonical value.
	Parse(raw string) (string, error)
	// Success returns the canonical success status.
	Success() string
}

// ErrorInspector extracts the status and message from an invocation error.
type ErrorInspector interface {
	// FromError returns the status, message, and whether the error is recognized.
	FromError(err error) (code string, message string, ok bool)
}
