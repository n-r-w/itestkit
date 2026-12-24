package httpkit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/n-r-w/itestkit/v2"
)

// waitForHTTPStateHandler prevents a wait loop from nesting inside core await.
type waitForHTTPStateHandler[C any] struct{ itestkit.Handler[C] }

// waitForHTTPStateStepKindContract verifies load-time and runtime validation is available.
var (
	_ itestkit.Handler[any]      = waitForHTTPStateHandler[any]{}
	_ itestkit.StepKindValidator = waitForHTTPStateHandler[any]{}
)

// ValidateStepKind prevents the core from adding an outer retry budget.
func (waitForHTTPStateHandler[C]) ValidateStepKind(kind itestkit.StepKind) error {
	if kind == itestkit.StepKindAwait {
		return fmt.Errorf("%s does not support await", WaitForHTTPStateHandlerName)
	}
	return nil
}

// waitForHTTPStateRequest defines the HTTP observation and the event that wakes a retry.
type waitForHTTPStateRequest struct {
	// Stream names an open case stream.
	Stream string `json:"stream"`
	// Event optionally filters the wakeup event type.
	Event string `json:"event"`
	// EventMatch optionally filters the wakeup event data.
	EventMatch jsontext.Value `json:"event_match"`
	// Request is the repeated live HTTP observation.
	Request *Request `json:"request"`
	// Expect is the expected normalized HTTP response.
	Expect jsontext.Value `json:"expect"`
	// ExpectMode is partial by default, or exact.
	ExpectMode itestkit.MatchMode `json:"expect_mode"`
	// TimeoutMS bounds the entire observation and wait loop.
	TimeoutMS int `json:"timeout_ms"`
}

// decodeExpectation uses the same matcher validation rules as the core comparator.
func decodeExpectation(raw jsontext.Value, mode itestkit.MatchMode) (any, error) {
	expected, err := itestkit.DecodeExpectedJSON(raw)
	if err != nil {
		return nil, err
	}
	if validationErr := itestkit.ValidateExpectedJSON(expected, mode); validationErr != nil {
		return nil, validationErr
	}
	return expected, nil
}

// waitForHTTPState validates the operation before making any HTTP observations.
func (c config) waitForHTTPState(ctx context.Context, harness any, spec waitForHTTPStateRequest) (*Response, error) {
	if spec.Request == nil || len(spec.Expect) == 0 {
		return nil, errors.New("WaitForHTTPState request and expect are required")
	}
	mode := spec.ExpectMode
	if mode == "" {
		mode = itestkit.MatchModePartial
	}
	expected, err := decodeExpectation(spec.Expect, mode)
	if err != nil {
		return nil, fmt.Errorf("invalid WaitForHTTPState expectation: %w", err)
	}
	filter, err := newEventFilter(spec.Event, eventFormatJSON, spec.EventMatch)
	if err != nil {
		return nil, err
	}
	streams, err := c.resolveStreams(harness)
	if err != nil {
		return nil, err
	}
	stream, err := streams.get(spec.Stream)
	if err != nil {
		return nil, err
	}
	timeout, err := operationTimeout(spec.TimeoutMS, c.timeout)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	wait := stateWait{streams: streams, stream: stream, name: spec.Stream, filter: filter, expected: expected, mode: mode}
	return c.observeState(ctx, harness, spec.Request, wait)
}

// stateWait holds one validated, generation-bound event wait and response expectation.
type stateWait struct {
	streams *SSEStreams
	stream  *sseStream
	// name identifies the stream for retirement after terminal read errors.
	name string
	// filter identifies events that justify another HTTP observation.
	filter eventFilter
	// expected is a validated lossless JSON tree.
	expected any
	// mode controls response comparison.
	mode itestkit.MatchMode
}

// observeState retries only a successful HTTP observation that does not match the expectation.
func (c config) observeState(ctx context.Context, harness any, spec *Request, wait stateWait) (*Response, error) {
	// Stream closure interrupts observations, but only the wait context owns the overall deadline.
	observationCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(wait.stream.ctx, cancel)
	defer stop()

	var lastMismatch error
	attempts, wakeups := 0, 0
	finish := func(err error) error {
		if expiry := ctx.Err(); expiry != nil {
			err = expiry
		} else if closed := wait.stream.ctx.Err(); err == nil && closed != nil {
			return fmt.Errorf("SSE stream %q is closed: %w", wait.name, closed)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			timeout := fmt.Errorf("WaitForHTTPState timed out (HTTP attempts: %d, matching SSE wakeups: %d): %w",
				attempts, wakeups, err)
			return errors.Join(timeout, lastMismatch)
		}
		return err
	}
	for {
		if err := finish(nil); err != nil {
			return nil, err
		}
		attempts++
		response, err := c.call(observationCtx, harness, spec, live)
		if err != nil {
			return nil, finish(err)
		}
		actual, err := itestkit.NormalizeJSONValue(response)
		if err != nil {
			return nil, fmt.Errorf("normalize HTTP state: %w", err)
		}
		mismatch := itestkit.MatchExpectedJSON(wait.expected, actual, wait.mode)
		if mismatch == nil {
			// Check the bound instance directly; its cancellation callback may not have run yet.
			if finishErr := finish(nil); finishErr != nil {
				return nil, finishErr
			}
			return response, nil
		}
		lastMismatch = mismatch
		policy := readPolicy{count: 1, allowEOF: false, allowTruncation: false}
		if _, readErr := wait.streams.read(ctx, wait.name, wait.stream, policy, wait.filter); readErr != nil {
			return nil, finish(readErr)
		}
		wakeups++
	}
}
