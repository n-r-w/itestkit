package itestkit

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cenkalti/backoff/v7"
)

// failureKind separates failures eligible for case-level status matching from engine failures.
type failureKind int

// Cleanup failures are collected separately by runCase regardless of their underlying cause.
const (
	failureInvocation failureKind = iota
	failureExpectation
	failureFramework
	failureRetry
)

// stepFailure records a failure without mistaking a diagnostic wrapper for a raw invocation error.
type stepFailure struct {
	// kind is the failure's provenance.
	kind failureKind
	// err is the diagnostic cause.
	err error
	// invokeErr is populated only for an unconsumed raw invocation error.
	invokeErr error
}

// newStepFailure records a failure of known provenance.
func newStepFailure(kind failureKind, err error) *stepFailure {
	failure := &stepFailure{kind: kind, err: err, invokeErr: nil}
	if kind == failureInvocation {
		failure.invokeErr = err
	}
	return failure
}

// stepOutcome records a successful projection or the failure of an attempt.
type stepOutcome struct {
	// output holds the normalized snapshot if produced is true.
	output any
	// produced distinguishes a JSON null output from an outputless invocation.
	produced bool
	// failure reports the outcome if the step did not pass.
	failure *stepFailure
}

// failedStep creates a result without an output projection.
func failedStep(kind failureKind, err error) stepOutcome {
	return stepOutcome{output: nil, produced: false, failure: newStepFailure(kind, err)}
}

// executeCaseStep resolves fixture input before invoking or scheduling retries.
func executeCaseStep[C any](ctx context.Context, harness C, step Step[C], outputs map[string]any,
	inspector ErrorInspector,
) stepOutcome {
	if step.Handler == nil {
		return failedStep(failureFramework, errors.New("handler is nil"))
	}
	if err := validateHandlerStepKind(step.Handler, step.Kind); err != nil {
		return failedStep(failureFramework, err)
	}
	request, err := resolveStepRequest(step, outputs)
	if err != nil {
		return failedStep(failureFramework, fmt.Errorf("resolve request: %w", err))
	}
	step.Request = request
	if step.expect != nil && step.expect.form == expectedTemplated {
		value, resolveErr := step.expect.resolved(step.expectMode, outputs)
		if resolveErr != nil {
			return failedStep(failureFramework, resolveErr)
		}
		step.expect = &responseExpectation{value: value, form: expectedExpression, decodedRootNull: false}
	}
	if step.Kind == StepKindAwait {
		return executeAwaitStep(ctx, harness, step, inspector)
	}
	return invokeStep(ctx, harness, step, inspector)
}

// invokeStep invokes the handler once and applies the appropriate step expectation.
func invokeStep[C any](ctx context.Context, harness C, step Step[C], inspector ErrorInspector) stepOutcome {
	raw, err := step.Handler.Invoke(ctx, harness, step.Request)
	// Neither a late response nor a timeout raised by the runner is evidence of a match.
	if step.Kind == StepKindAwait && (step.expect != nil || step.expectError != nil) {
		if expiry := awaitExpiry(ctx); expiry != nil {
			return failedStep(failureRetry, expiry)
		}
	}
	if step.expectError != nil {
		if mismatch := step.expectError.match(inspector, err); mismatch != nil {
			return failedStep(failureExpectation, mismatch)
		}
		return stepOutcome{}
	}
	if err != nil {
		// Keep the legacy last raw response for diagnostics if no projection succeeds.
		return stepOutcome{output: raw, produced: false, failure: newStepFailure(failureInvocation, err)}
	}
	normalized, err := step.Handler.NormalizeResponse(raw)
	if err != nil {
		return failedStep(failureFramework, fmt.Errorf("normalize actual response: %w", err))
	}
	output, err := NormalizeJSONValue(normalized)
	if err != nil {
		return failedStep(failureFramework, fmt.Errorf("project actual response: %w", err))
	}
	// An already canonical handler result can alias state the handler will later change.
	result := stepOutcome{output: cloneJSONTree(output), produced: true, failure: nil}
	if step.expect != nil {
		result.failure = evaluateResponse(*step.expect, step.expectMode, step.Handler, result.output, nil)
	}
	return result
}

// awaitState retains the most recent retry diagnostics without overwriting a
// normalized mismatch when a later attempt returns a raw invocation error.
type awaitState struct {
	// attempts is the number of handler calls made.
	attempts int
	// output holds an observed response for diagnostics.
	output any
	// projected marks an owned observation, even if its value is null.
	projected bool
	// mismatch holds the latest expectation failure.
	mismatch error
	// invocation holds the most recent raw invocation failure.
	invocation error
}

// record keeps the latest error of each relevant kind and the best response observation.
func (state *awaitState) record(outcome stepOutcome) {
	state.attempts++
	if outcome.produced || (!state.projected && outcome.output != nil) {
		state.output = outcome.output
	}
	state.projected = state.projected || outcome.produced
	if outcome.failure == nil {
		return
	}
	switch outcome.failure.kind {
	case failureExpectation:
		state.mismatch = outcome.failure.err
	case failureInvocation:
		state.invocation = outcome.failure.err
	case failureFramework, failureRetry:
		// These causes are handled by the retry controller.
	}
}

// exhaustion reports the policy and retained diagnostics without exposing status provenance.
func (state awaitState) exhaustion(retry AwaitRetry, cause error) error {
	var details strings.Builder
	fmt.Fprintf(&details, "await retry exhausted: policy={timeout_ms=%d interval_ms=%d max_attempts=%d} attempts=%d",
		retry.TimeoutMS, retry.IntervalMS, retry.MaxAttempts, state.attempts)
	if state.invocation != nil {
		fmt.Fprintf(&details, " last_error=%v", state.invocation)
	}
	if state.projected || state.output != nil {
		if raw, err := encodeIndentedJSON(state.output); err == nil {
			fmt.Fprintf(&details, " last_response=%s", raw)
		}
	}
	if state.mismatch != nil {
		fmt.Fprintf(&details, " last_expectation=%v", state.mismatch)
	}
	return fmt.Errorf("%s: %w", details.String(), cause)
}

// executeAwaitStep limits retries by context and the optional attempt budget.
func executeAwaitStep[C any](ctx context.Context, harness C, step Step[C], inspector ErrorInspector) stepOutcome {
	if step.Retry == nil {
		return failedStep(failureFramework, errors.New("retry policy is required for await step"))
	}
	retry := *step.Retry
	if err := validateAwaitRetry(retry); err != nil {
		return failedStep(failureFramework, err)
	}
	awaitCtx, cancel := context.WithTimeout(ctx, time.Duration(retry.TimeoutMS)*time.Millisecond)
	defer cancel()
	var state awaitState
	// Only the engine controls retry scheduling, even if a handler returns a backoff control error.
	retrySignal := errors.New("await attempt did not match")
	operation := func() (stepOutcome, error) {
		if expiry := awaitExpiry(awaitCtx); expiry != nil {
			return failedStep(failureRetry, expiry), backoff.Permanent(expiry)
		}
		outcome := invokeStep(awaitCtx, harness, step, inspector)
		state.record(outcome)
		if outcome.failure == nil {
			return outcome, nil
		}
		if outcome.failure.kind == failureFramework || outcome.failure.kind == failureRetry {
			return outcome, backoff.Permanent(outcome.failure.err)
		}
		return outcome, retrySignal
	}
	outcome, err := backoff.Retry(awaitCtx, operation,
		backoff.WithBackOff(backoff.NewConstantBackOff(time.Duration(retry.IntervalMS)*time.Millisecond)),
		backoff.WithMaxElapsedTime(0), backoff.WithMaxTries(uint(retry.MaxAttempts)),
	)
	if err == nil || (outcome.failure != nil && outcome.failure.kind == failureFramework) {
		return outcome
	}
	// An expectation-free observation may succeed precisely once the window ends.
	if allowFinalProbe(awaitCtx, ctx, step, state.attempts) {
		// The legacy probe receives a canceled context even if the deadline timer is still publishing it.
		<-awaitCtx.Done()
		if awaitExpiry(ctx) == nil {
			final := invokeStep(awaitCtx, harness, step, inspector)
			state.record(final)
			if final.failure == nil || final.failure.kind == failureFramework {
				return final
			}
		}
	}
	cause := awaitExhaustionCause(awaitCtx, outcome.failure)
	return failedStep(failureRetry, state.exhaustion(retry, cause))
}

// awaitExhaustionCause preserves context expiry even before cancellation is published.
func awaitExhaustionCause(ctx context.Context, failure *stepFailure) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	if failure != nil && failure.kind == failureRetry {
		return failure.err
	}
	return backoff.ErrExhausted
}

// awaitExpiry checks the wall clock too: an I/O timeout can beat the context's cancellation callback.
func awaitExpiry(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return nil
}

// allowFinalProbe preserves the legacy observation-window probe but not after parent expiry.
func allowFinalProbe[C any](awaitCtx, parent context.Context, step Step[C], attempts int) bool {
	return errors.Is(awaitExpiry(awaitCtx), context.DeadlineExceeded) && awaitExpiry(parent) == nil &&
		step.expect == nil && step.expectError == nil && (step.Retry.MaxAttempts == 0 || attempts < step.Retry.MaxAttempts)
}

// stepExecutionError adds fixture context to a diagnostic, not to the classified error.
func stepExecutionError[C any](step Step[C], cause error) error {
	return fmt.Errorf("step.id=%s kind=%s handler=%s: %w", step.ID, step.Kind, step.HandlerName, cause)
}
