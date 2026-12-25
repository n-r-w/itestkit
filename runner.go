// Package itestkit is a portable core for running integration tests on JSONC cases.
package itestkit

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/pmezard/go-difflib/difflib"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/semaphore"
)

const (
	// DefaultParallelCasesLimit sets the default limit of parallel cases when parallel mode is enabled.
	DefaultParallelCasesLimit = 10
	// DefaultJSONDiffContextLines specifies the number of context lines in the JSON-like diff output.
	DefaultJSONDiffContextLines = 3
	// responseDumpEnvVar specifies the name of the case for which a JSON dump of the actual response is needed.
	responseDumpEnvVar = "ITESTKIT_RESPONSE_DUMP"
	// diffExpectedFileName labels the expected response side in unified diffs.
	diffExpectedFileName = "expected"
	// diffActualFileName labels the actual response side in unified diffs.
	diffActualFileName = "actual"
)

// harnessFactory creates the harness used by a case subtest.
type harnessFactory[C any] interface{ New(*testing.T) C }

// suiteHarnessFactory associates a suite context with a case-level harness factory.
type suiteHarnessFactory[SC any, C any] struct {
	// suiteContext is the shared context from the suite setup.
	suiteContext SC
	caseFactory  SuiteCaseHarnessFactory[SC, C]
}

// New creates a case-level harness through a SuiteCaseHarnessFactory and a committed suite context.
func (factory suiteHarnessFactory[SC, C]) New(t *testing.T) C {
	return factory.caseFactory.NewCaseHarness(t, factory.suiteContext)
}

// ParallelismLimiter bounds concurrent cases across RunCases calls that share it.
// Create one with NewParallelismLimiter before passing it to WithParallelismLimiter.
type ParallelismLimiter struct {
	// slots creates one shared semaphore on first admission, after test flag parsing.
	slots func() *semaphore.Weighted
	// limit is the configured capacity before applying -parallel.
	limit int
}

// NewParallelismLimiter creates a shared limiter. Nonpositive limits use DefaultParallelCasesLimit.
func NewParallelismLimiter(limit int) *ParallelismLimiter {
	limit = parallelismLimitOrDefault(limit)
	return &ParallelismLimiter{
		limit: limit,
		slots: sync.OnceValue(func() *semaphore.Weighted {
			return semaphore.NewWeighted(int64(capByTestParallel(limit)))
		}),
	}
}

// Limit returns the combined capacity, capped by an explicit go test -parallel.
// Before flag parsing it reports the configured capacity without reserving slots.
func (limiter *ParallelismLimiter) Limit() int {
	return capByTestParallel(limiter.limit)
}

// RunCasesOption configures the behavior of RunCases.
type RunCasesOption func(*runCasesConfig)

// runCasesConfig stores parameters for running cases.
type runCasesConfig struct {
	inspector ErrorInspector
	// skip filters individual cases before harness creation.
	skip func(CaseInfo) (bool, string)
	// failFast stops execution after the first failed case.
	failFast bool
	// parallel enables concurrent case execution.
	parallel bool
	// parallelismLimit bounds a parallel run without a shared limiter.
	parallelismLimit int
	// parallelismLimiter bounds active cases jointly with other runs using it.
	parallelismLimiter *ParallelismLimiter
	// responseDumpCaseName selects a case for a sequential response dump.
	responseDumpCaseName string
}

// defaultRunCasesConfig returns the default configuration.
func defaultRunCasesConfig() runCasesConfig {
	return runCasesConfig{
		inspector:            AlwaysOKStatus(),
		skip:                 nil,
		failFast:             true,
		parallel:             false,
		parallelismLimit:     DefaultParallelCasesLimit,
		parallelismLimiter:   nil,
		responseDumpCaseName: strings.TrimSpace(os.Getenv(responseDumpEnvVar)),
	}
}

// effectiveParallelismLimit returns the current limit of parallel cases.
func (config runCasesConfig) effectiveParallelismLimit() int {
	return capByTestParallel(parallelismLimitOrDefault(config.parallelismLimit))
}

// capByTestParallel considers only explicitly set flags, not Go's GOMAXPROCS default.
func capByTestParallel(limit int) int {
	if !flag.Parsed() {
		return limit
	}
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "test.parallel" {
			if n, err := strconv.Atoi(f.Value.String()); err == nil && n > 0 {
				limit = min(limit, n)
			}
		}
	})
	return limit
}

// parallelismLimitOrDefault uses the default capacity when no positive limit was supplied.
func parallelismLimitOrDefault(limit int) int {
	if limit > 0 {
		return limit
	}
	return DefaultParallelCasesLimit
}

// applyRunCasesOptions applies custom run options.
func applyRunCasesOptions(options []RunCasesOption) runCasesConfig {
	config := defaultRunCasesConfig()
	for _, option := range options {
		if option == nil {
			continue
		}
		option(&config)
	}
	if config.responseDumpCaseName != "" {
		config.parallel = false
	}

	return config
}

// WithErrorInspector supplies the invocation error classifier.
func WithErrorInspector(inspector ErrorInspector) RunCasesOption {
	return func(cfg *runCasesConfig) { cfg.inspector = inspector }
}

// WithCaseSkip asks a predicate whether to skip a case before its harness is made.
func WithCaseSkip(predicate func(CaseInfo) (skip bool, reason string)) RunCasesOption {
	return func(cfg *runCasesConfig) { cfg.skip = predicate }
}

// WithContinueOnFailure disables fail-fast and runs all cases to completion.
func WithContinueOnFailure() RunCasesOption {
	return func(config *runCasesConfig) {
		config.failFast = false
	}
}

// WithParallelCases enables parallel running of cases.
// Each run defaults to DefaultParallelCasesLimit unless a local or shared limit is set.
// An explicit go test -parallel caps either limit without enabling parallel mode itself.
func WithParallelCases() RunCasesOption {
	return func(config *runCasesConfig) {
		config.parallel = true
	}
}

// WithParallelismLimit enables parallel mode and sets a per-run limit capped by explicit -parallel.
// Nonpositive values leave the configured limit unchanged.
func WithParallelismLimit(limit int) RunCasesOption {
	return func(config *runCasesConfig) {
		config.parallel = true
		if limit <= 0 {
			return
		}
		config.parallelismLimit = limit
	}
}

// WithParallelismLimiter enables parallel execution with a shared case limit.
// A nil limiter is ignored. A shared limiter takes precedence over WithParallelismLimit
// in either order. An explicit -parallel caps the combined capacity, not each run separately.
func WithParallelismLimiter(limiter *ParallelismLimiter) RunCasesOption {
	return func(config *runCasesConfig) {
		if limiter != nil {
			config.parallel = true
			config.parallelismLimiter = limiter
		}
	}
}

// RunCases executes a set of cases through a suite lifecycle (setup once / teardown once).
func RunCases[SC any, C any](
	t *testing.T,
	cases []Case[C],
	lifecycle SuiteLifecycle[SC],
	caseFactory SuiteCaseHarnessFactory[SC, C],
	options ...RunCasesOption,
) {
	config := applyRunCasesOptions(options)
	inspector := config.inspector
	err := withSuiteLifecycle(t, lifecycle, func(suiteContext SC) error {
		harnessFactory := suiteHarnessFactory[SC, C]{
			suiteContext: suiteContext,
			caseFactory:  caseFactory,
		}

		return executeCases(t, cases, harnessFactory, inspector, config)
	})
	if err != nil {
		t.Fatalf("\n%s", err)
	}
}

// withSuiteLifecycle performs setup/teardown suite and guarantees teardown even in panic.
func withSuiteLifecycle[SC any](
	t *testing.T,
	lifecycle SuiteLifecycle[SC],
	run func(suiteContext SC) error,
) (err error) {
	t.Helper()

	suiteContext, err := lifecycle.SetupSuite(t)
	if err != nil {
		return fmt.Errorf("setup suite: %w", err)
	}

	defer func() {
		teardownErr := lifecycle.TeardownSuite(t, suiteContext)
		if teardownErr != nil {
			wrappedTeardownErr := fmt.Errorf("teardown suite: %w", teardownErr)
			if err == nil {
				err = wrappedTeardownErr
			} else {
				err = errors.Join(err, wrappedTeardownErr)
			}
		}

		if recovered := recover(); recovered != nil {
			panic(recovered)
		}
	}()

	return run(suiteContext)
}

// executeCases executes cases according to the fail-fast/continue settings.
func executeCases[C any](
	t *testing.T,
	cases []Case[C],
	harnessFactory harnessFactory[C],
	inspector ErrorInspector,
	config runCasesConfig,
) error {
	cases = selectResponseDumpCase(cases, config.responseDumpCaseName)

	if config.parallel {
		return executeCasesInParallel(t, cases, harnessFactory, inspector, config)
	}

	runner := func(runContext context.Context, testCase Case[C]) error {
		var caseErr error
		ok := t.Run(testCase.Name, func(t *testing.T) {
			if err := runCase(runContext, t, testCase, harnessFactory, inspector, config); err != nil {
				caseErr = err
				t.Fail()
			}
		})

		return buildCaseExecutionError(testCase.Name, ok, caseErr)
	}

	return executeCasesWithRunner(t.Context(), cases, runner, config)
}

// selectResponseDumpCase leaves only the case for which a response dump was requested.
func selectResponseDumpCase[C any](
	cases []Case[C],
	caseName string,
) []Case[C] {
	if caseName == "" {
		return cases
	}

	for _, testCase := range cases {
		if testCase.Name == caseName {
			return []Case[C]{testCase}
		}
	}

	return nil
}

// executeCasesInParallel runs cases in parallel and supports cancellation on first fail.
func executeCasesInParallel[C any](
	t *testing.T,
	cases []Case[C],
	harnessFactory harnessFactory[C],
	inspector ErrorInspector,
	config runCasesConfig,
) error {
	if config.failFast {
		return executeCasesInParallelFailFast(t, cases, harnessFactory, inspector, config)
	}

	return executeCasesInParallelContinue(t, cases, harnessFactory, inspector, config)
}

// executeCasesInParallelFailFast runs cases in parallel and returns the first error.
func executeCasesInParallelFailFast[C any](
	t *testing.T,
	cases []Case[C],
	harnessFactory harnessFactory[C],
	inspector ErrorInspector,
	config runCasesConfig,
) error {
	group, runContext := errgroup.WithContext(t.Context())
	var slots *semaphore.Weighted
	var cancelRun context.CancelFunc
	var cancelOnce sync.Once
	if config.parallelismLimiter == nil {
		group.SetLimit(config.effectiveParallelismLimit())
	} else {
		slots = config.parallelismLimiter.slots()
		runContext, cancelRun = context.WithCancel(t.Context())
		defer cancelRun()
	}

	for _, testCase := range cases {
		// Waiting on the shared limiter must stop if this group fails.
		if slots != nil {
			if err := slots.Acquire(runContext, 1); err != nil {
				break
			}
			if runContext.Err() != nil {
				slots.Release(1)
				break
			}
		}

		group.Go(func() error {
			if slots != nil {
				defer slots.Release(1)
			}
			ok, caseErr := runParallelCase(runContext, t, testCase, harnessFactory, inspector, config)
			if errors.Is(caseErr, context.Canceled) && runContext.Err() != nil {
				caseErr = nil
			}

			err := buildCaseExecutionError(testCase.Name, ok, caseErr)
			if slots == nil || err == nil {
				return err
			}

			// Close this run's admission before releasing the slot, and only report the error that closed it.
			var firstErr error
			cancelOnce.Do(func() {
				firstErr = err
				cancelRun()
			})
			return firstErr
		})
	}

	return group.Wait()
}

// executeCasesInParallelContinue runs all cases in parallel and returns an aggregated error.
func executeCasesInParallelContinue[C any](
	t *testing.T,
	cases []Case[C],
	harnessFactory harnessFactory[C],
	inspector ErrorInspector,
	config runCasesConfig,
) error {
	runContext := t.Context()
	var slots *semaphore.Weighted
	if config.parallelismLimiter != nil {
		slots = config.parallelismLimiter.slots()
	} else {
		slots = semaphore.NewWeighted(int64(config.effectiveParallelismLimit()))
	}

	var errorsMu sync.Mutex
	executionErrors := make([]error, 0, len(cases))
	appendExecutionError := func(err error) {
		errorsMu.Lock()
		executionErrors = append(executionErrors, err)
		errorsMu.Unlock()
	}

	var waitGroup sync.WaitGroup

	for _, testCase := range cases {
		// Acquire before starting a goroutine so pending cases use no goroutines.
		if err := slots.Acquire(runContext, 1); err != nil {
			break
		}

		waitGroup.Go(func() {
			defer slots.Release(1)

			ok, caseErr := runParallelCase(runContext, t, testCase, harnessFactory, inspector, config)
			if err := buildCaseExecutionError(testCase.Name, ok, caseErr); err != nil {
				appendExecutionError(err)
			}
		})
	}

	waitGroup.Wait()

	errorsMu.Lock()
	joinedErr := errors.Join(executionErrors...)
	errorsMu.Unlock()

	if joinedErr == nil {
		return nil
	}

	return joinedErr
}

// runParallelCase runs the case in subtest and returns a business error along with the result t.Run.
func runParallelCase[C any](
	runContext context.Context,
	t *testing.T,
	testCase Case[C],
	harnessFactory harnessFactory[C],
	inspector ErrorInspector,
	config runCasesConfig,
) (ok bool, caseErr error) {
	ok = t.Run(testCase.Name, func(t *testing.T) {
		// Another shared worker can fail after this case was admitted but before its subtest starts.
		if config.failFast && config.parallelismLimiter != nil && runContext.Err() != nil {
			return
		}
		caseErr = runCase(runContext, t, testCase, harnessFactory, inspector, config)
	})

	return ok, caseErr
}

// buildCaseExecutionError generates the final case execution error.
func buildCaseExecutionError(caseName string, ok bool, caseErr error) error {
	if caseErr != nil {
		return fmt.Errorf("--- CASE %q FAILED: ---\n%w", caseName, caseErr)
	}
	if !ok {
		return fmt.Errorf("--- CASE %q FAILED ---", caseName)
	}

	return nil
}

// executeCasesWithRunner controls fail-fast and aggregation of case execution errors.
func executeCasesWithRunner[C any](
	runContext context.Context,
	cases []Case[C],
	runner func(runContext context.Context, testCase Case[C]) error,
	config runCasesConfig,
) error {
	executionErrors := make([]error, 0, len(cases))

	for _, testCase := range cases {
		err := runner(runContext, testCase)
		if err == nil {
			continue
		}
		if config.failFast {
			return err
		}
		executionErrors = append(executionErrors, err)
	}

	if len(executionErrors) == 0 {
		return nil
	}

	return errors.Join(executionErrors...)
}

// runCase executes one case, keeping invocation failures separate from fatal
// framework, expectation, retry, and cleanup failures.
func runCase[C any](
	runContext context.Context,
	t *testing.T,
	testCase Case[C],
	harnessFactory harnessFactory[C],
	inspector ErrorInspector,
	config runCasesConfig,
) error {
	t.Helper()
	if config.skip != nil {
		info := CaseInfo{Name: testCase.Name, SourcePath: testCase.SourcePath,
			Description: testCase.Description, Labels: slices.Clone(testCase.Labels)}
		if skip, reason := config.skip(info); skip {
			t.Skip(reason)
		}
	}
	if inspector == nil {
		inspector = AlwaysOKStatus()
	}
	harness := harnessFactory.New(t)
	outputs := make(map[string]any, len(testCase.Steps))
	var stopped *stepFailure
	var cleanupErrors []error
	for _, step := range testCase.Steps {
		if step.Kind != StepKindCleanup && (stopped != nil || len(cleanupErrors) > 0) {
			continue
		}
		outcome := executeCaseStep(runContext, harness, step, outputs, inspector)
		if outcome.failure != nil {
			if step.Kind == StepKindCleanup {
				cleanupErrors = append(cleanupErrors, stepExecutionError(step, outcome.failure.err))
			} else {
				stopped = &stepFailure{kind: outcome.failure.kind, err: stepExecutionError(step, outcome.failure.err),
					invokeErr: outcome.failure.invokeErr}
			}
			continue
		}
		if outcome.produced {
			outputs[step.ID] = outcome.output
		}
	}
	// Join only diagnostics, never the input to an error inspector.
	if len(cleanupErrors) > 0 {
		if stopped != nil {
			cleanupErrors = append([]error{stopped.err}, cleanupErrors...)
		}
		return fmt.Errorf("%q: cleanup failed: %w", testCase.SourcePath, errors.Join(cleanupErrors...))
	}
	return assertCaseResult(testCase, stopped, outputs, inspector, config.responseDumpCaseName != "")
}

// assertCaseResult enforces provenance before considering the case-level assertions.
func assertCaseResult[C any](testCase Case[C], failure *stepFailure, outputs map[string]any,
	inspector ErrorInspector, dump bool,
) error {
	if failure != nil && failure.kind != failureInvocation {
		return fmt.Errorf("%q: %w", testCase.SourcePath, failure.err)
	}
	assertion := testCase.Assert
	if assertion.Code != testCase.SuccessCode {
		var invokeErr error
		if failure != nil {
			invokeErr = failure.invokeErr
		}
		want := errorExpectation{code: assertion.Code, messageContains: assertion.MessageContains}
		if err := want.match(inspector, invokeErr); err != nil {
			return fmt.Errorf("%q: %w", testCase.SourcePath, err)
		}
	} else if failure != nil {
		return fmt.Errorf("%q: unexpected error: %w", testCase.SourcePath, failure.err)
	}
	if dump {
		return dumpCaseResponse(testCase, outputs)
	}
	if assertion.Code != testCase.SuccessCode || (assertion.Response == nil && assertion.ResponseMode == "") {
		return nil
	}
	return assertCaseResponse(testCase, outputs)
}

// assertCaseResponse applies the same response pipeline used by step expectations.
func assertCaseResponse[C any](testCase Case[C], outputs map[string]any) error {
	assertion := testCase.Assert
	mode, err := parseResponseMode(assertion.ResponseMode)
	if err != nil {
		return fmt.Errorf("%q: field assert.response_mode: %w", testCase.SourcePath, err)
	}
	target, actual, err := caseResponseTarget(testCase, outputs, false)
	if err != nil {
		return err
	}
	expect, ok := assertion.Response.(*responseExpectation)
	if !ok {
		expect, err = constructResponseExpectation(assertion.Response, mode)
		if err != nil {
			return err
		}
	}
	if failure := evaluateResponse(*expect, mode, target.Handler, actual, outputs); failure != nil {
		return fmt.Errorf("%q: %w", testCase.SourcePath, failure.err)
	}
	if assertion.MessageContains != "" && !strings.Contains(fmt.Sprint(actual), assertion.MessageContains) {
		return fmt.Errorf("%q: expected successful response to contain %q", testCase.SourcePath, assertion.MessageContains)
	}
	return nil
}

// caseResponseTarget selects an explicit output, the last output-producing action,
// or, in dump mode, the last output-producing non-cleanup step.
func caseResponseTarget[C any](testCase Case[C], outputs map[string]any, dump bool) (Step[C], any, error) {
	explicit := testCase.Assert.ResponseFromStep
	var fallback Step[C]
	for _, step := range slices.Backward(testCase.Steps) {
		output, produced := outputs[step.ID]
		if !produced {
			continue
		}
		if step.ID == explicit || (explicit == "" && step.Kind == StepKindAction) {
			return step, output, nil
		}
		if fallback.ID == "" && step.Kind != StepKindCleanup {
			fallback = step
		}
	}
	if explicit != "" {
		return Step[C]{}, nil, fmt.Errorf("%q: response from step %q is not available", testCase.SourcePath, explicit)
	}
	if dump && fallback.ID != "" {
		return fallback, outputs[fallback.ID], nil
	}
	return Step[C]{}, nil, fmt.Errorf("%q: no output-producing step is available for response selection",
		testCase.SourcePath)
}

// dumpCaseResponse prints the selected response rather than checking assert.response.
func dumpCaseResponse[C any](testCase Case[C], outputs map[string]any) error {
	_, actual, err := caseResponseTarget(testCase, outputs, true)
	if err != nil {
		return fmt.Errorf("response dump: %w", err)
	}
	data, err := encodeIndentedJSON(actual)
	if err != nil {
		return fmt.Errorf("response dump failed: %w", err)
	}
	return errors.New("ITESTKIT_RESPONSE_DUMP_BEGIN\n" + data + "\nITESTKIT_RESPONSE_DUMP_END")
}

// jsonLikeDiff builds human-readable diff output for JSON-like values.
func jsonLikeDiff(expected, actual any) (string, error) {
	expectedJSON, err := encodeIndentedJSON(expected)
	if err != nil {
		return "", fmt.Errorf("encode expected response JSON view: %w", err)
	}
	actualJSON, err := encodeIndentedJSON(actual)
	if err != nil {
		return "", fmt.Errorf("encode actual response JSON view: %w", err)
	}

	diff, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        difflib.SplitLines(expectedJSON),
		FromFile: diffExpectedFileName,
		FromDate: "",
		B:        difflib.SplitLines(actualJSON),
		ToFile:   diffActualFileName,
		ToDate:   "",
		Eol:      "",
		Context:  DefaultJSONDiffContextLines,
	})
	if err != nil {
		return "", fmt.Errorf("build response JSON diff: %w", err)
	}
	return diff, nil
}

// encodeIndentedJSON marshals canonical JSON in deterministic human-readable form.
func encodeIndentedJSON(value any) (string, error) {
	data, err := json.Marshal(value, json.Deterministic(true), jsontext.Multiline(true), jsontext.WithIndent("  "))
	return string(data), err
}
