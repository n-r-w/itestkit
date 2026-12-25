package itestkit

import (
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// TestNewParallelismLimiter checks the explicit and fallback capacities.
func TestNewParallelismLimiter(t *testing.T) {
	t.Parallel()

	if rerunWithoutParallelFlag(t) {
		return
	}
	require.Equal(t, 3, NewParallelismLimiter(3).Limit())
	require.Equal(t, DefaultParallelCasesLimit, NewParallelismLimiter(0).Limit())
	require.Equal(t, DefaultParallelCasesLimit, NewParallelismLimiter(-1).Limit())
}

// Package initialization must not freeze the pre-parse capacity.
var (
	earlyLimiter = NewParallelismLimiter(8)
	earlyLimit   = earlyLimiter.Limit()
)

// rerunWithoutParallelFlag isolates scenarios that require their configured capacity.
func rerunWithoutParallelFlag(t *testing.T) bool {
	t.Helper()
	explicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "test.parallel" {
			explicit = true
		}
	})
	if explicit {
		runParallelismBinary(t, 0)
	}
	return explicit
}

// runParallelismBinary runs only the calling test with a fresh flag set.
func runParallelismBinary(t *testing.T, limit int) {
	t.Helper()
	binary, err := os.Executable()
	require.NoError(t, err)
	args := []string{"-test.run=^" + t.Name() + "$", "-test.timeout=30s", "-test.v"}
	if limit > 0 {
		args = append(args, "-test.parallel="+strconv.Itoa(limit))
	}
	cmd := exec.CommandContext(t.Context(), binary, args...)
	cmd.Env = append(cmd.Environ(), "ITESTKIT_TEST_PARALLEL="+strconv.Itoa(limit), "GOMAXPROCS=2")
	output, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "parallel=%d: %s", limit, output)
	t.Logf("parallel=%d: %s", limit, output)
}

// TestRunCases_ParallelFlag checks both failure policies, including an explicit Go default.
func TestRunCases_ParallelFlag(t *testing.T) {
	t.Parallel()

	// Arrange: zero means omitted, even though the child has GOMAXPROCS=2.
	value := os.Getenv("ITESTKIT_TEST_PARALLEL")
	if value == "" {
		for _, limit := range []int{0, 1, 2, 8} {
			runParallelismBinary(t, limit)
		}
		return
	}

	// Act and assert: exercise each configuration with successful cases.
	for _, mode := range []string{"fail-fast", "continue"} {
		check := func(name string, want int, options ...RunCasesOption) {
			if mode == "continue" {
				options = append(options, WithContinueOnFailure())
			}
			t.Run(mode+"-"+name, func(t *testing.T) {
				t.Parallel()
				config := applyRunCasesOptions(options)
				capacity := 1
				if config.parallel {
					capacity = config.effectiveParallelismLimit()
				}
				checkAdmissionPeak(t, capacity, want, options)
			})
		}
		switch value {
		case "0":
			check("local", 8, WithParallelismLimit(8))
			check("default", 10, WithParallelCases())
		case "1":
			check("local", 1, WithParallelismLimit(8))
		case "2":
			check("local", 2, WithParallelCases(), WithParallelismLimit(8))
			check("default", 2, WithParallelCases())
		case "8":
			check("local", 2, WithParallelismLimit(2))
			check("sequential", 1)
		}
	}
}

// TestRunCases_SharedParallelismLimiter checks the combined cap across two failure policies.
func TestRunCases_SharedParallelismLimiter(t *testing.T) {
	t.Parallel()

	// Arrange.
	value := os.Getenv("ITESTKIT_TEST_PARALLEL")
	if value == "" {
		runParallelismBinary(t, 0)
		runParallelismBinary(t, 2)
		runParallelismBinary(t, 8)
		return
	}
	limiter, local := earlyLimiter, WithParallelismLimit(8)
	if value == "0" {
		limiter = NewParallelismLimiter(2)
	} else if value == "8" {
		limiter, local = NewParallelismLimiter(2), WithParallelismLimit(1)
	}
	shared := WithParallelismLimiter(limiter)

	// Act.
	checkAdmissionPeak(t, limiter.Limit(), 2,
		[]RunCasesOption{local, shared},
		[]RunCasesOption{shared, local, WithContinueOnFailure()},
	)

	// Assert. Two independent local limits of one could also give a combined peak of two.
	if value == "8" {
		checkAdmissionPeak(t, 2, 2, []RunCasesOption{local, shared})
		checkAdmissionPeak(t, 2, 2, []RunCasesOption{shared, local, WithContinueOnFailure()})
	}
	require.Equal(t, 8, earlyLimit)
	require.Equal(t, 2, limiter.Limit())
}

// checkAdmissionPeak keeps the reported capacity occupied, releasing one handler per new arrival.
func checkAdmissionPeak(t *testing.T, capacity, want int, groups ...[]RunCasesOption) {
	t.Helper()
	const count = 16
	total := count * len(groups)
	started := make(chan struct{}, total)
	release := make(chan struct{})
	var active, peak atomic.Int32
	var runs sync.WaitGroup
	for _, options := range groups {
		runs.Go(func() {
			runParallelismTestGroup(t, count, func() {
				current := active.Add(1)
				for previous := peak.Load(); current > previous && !peak.CompareAndSwap(previous, current); {
					previous = peak.Load()
				}
				defer active.Add(-1)
				started <- struct{}{}
				<-release
			}, options...)
		})
	}

	// Keep the gate closed until full; a timeout only guards against stalled admission.
	timeout := time.After(5 * time.Second)
	for i := range total {
		select {
		case <-started:
			if i+1 >= capacity {
				release <- struct{}{}
			}
		case <-timeout:
			t.Error("case admission stalled")
			close(release)
			runs.Wait()
			return
		}
	}
	close(release)
	runs.Wait()
	t.Logf("peak=%d", peak.Load())
	require.EqualValues(t, want, peak.Load())
	require.Zero(t, active.Load())
}

// TestExecuteCases_SharedLimiterFailFastStopsAdmission stresses a queued case with one shared slot.
func TestExecuteCases_SharedLimiterFailFastStopsAdmission(t *testing.T) {
	t.Parallel()

	// Arrange.
	limiter := NewParallelismLimiter(1)
	option := WithParallelismLimiter(limiter)
	config := applyRunCasesOptions([]RunCasesOption{option})
	ctrl := gomock.NewController(t)
	factory := newMockHarnessFactory(ctrl)
	var harnesses atomic.Int32
	factory.EXPECT().NewCaseHarness(gomock.Any(), struct{}{}).AnyTimes().DoAndReturn(func(*testing.T, struct{}) any {
		harnesses.Add(1)
		return nil
	})
	firstErr := errors.New("action failed")
	failing := newMockHandler(t, ctrl)
	failing.EXPECT().Invoke(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().Return(nil, firstErr)
	cases := []Case[any]{newRunnerPolicyTestCase("failing"), newRunnerPolicyTestCase("queued")}
	cases[0].Steps[0].Handler = failing
	inspector := NewMockErrorInspector(ctrl)

	for attempt := range 200 {
		// Act.
		harnesses.Store(0)
		err := executeCases(t, cases, factory, inspector, config)

		// Assert.
		require.ErrorIs(t, err, firstErr)
		require.Equalf(t, int32(1), harnesses.Load(), "attempt %d", attempt)
	}

	// A subsequent run must still be able to acquire the slot and execute successfully.
	runParallelismTestGroup(t, 1, func() {}, option)
}

// TestExecuteCases_SharedLimiterFailFastCancelsActiveCase checks that cancellation is local to the failing run.
func TestExecuteCases_SharedLimiterFailFastCancelsActiveCase(t *testing.T) {
	t.Parallel()
	if rerunWithoutParallelFlag(t) {
		return
	}

	// Arrange.
	ctrl := gomock.NewController(t)
	factory := newMockHarnessFactory(ctrl)
	var harnesses atomic.Int32
	factory.EXPECT().NewCaseHarness(gomock.Any(), struct{}{}).AnyTimes().DoAndReturn(func(*testing.T, struct{}) any {
		harnesses.Add(1)
		return nil
	})
	firstErr := errors.New("action failed")
	siblingErr := errors.New("sibling stopped after cancellation")
	limiter := NewParallelismLimiter(2)
	option := WithParallelismLimiter(limiter)
	started := make(chan struct{})
	continueStarting := make(chan struct{})
	continueDone := make(chan struct{})
	canceled := make(chan error, 1)
	failing := newMockHandler(t, ctrl)
	failing.EXPECT().Invoke(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _, _ any) (any, error) {
			select {
			case <-continueStarting:
				return nil, firstErr
			case <-time.After(5 * time.Second):
				return nil, context.DeadlineExceeded
			}
		},
	)
	waiting := newMockHandler(t, ctrl)
	waiting.EXPECT().Invoke(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _, _ any) (any, error) {
			close(started)
			select {
			case <-ctx.Done():
				canceled <- ctx.Err()
				select {
				case <-continueDone:
					return nil, siblingErr
				case <-time.After(5 * time.Second):
					return nil, context.DeadlineExceeded
				}
			case <-time.After(5 * time.Second):
				return nil, context.DeadlineExceeded
			}
		},
	)
	cases := []Case[any]{
		newRunnerPolicyTestCase("failing"), newRunnerPolicyTestCase("waiting"), newRunnerPolicyTestCase("queued"),
	}
	cases[0].Steps[0].Handler = failing
	cases[1].Steps[0].Handler = waiting
	config := applyRunCasesOptions([]RunCasesOption{option})
	continueConfig := applyRunCasesOptions([]RunCasesOption{option, WithContinueOnFailure()})
	continueFactory := newMockHarnessFactory(ctrl)
	continueFactory.EXPECT().NewCaseHarness(gomock.Any(), struct{}{}).Return(nil)
	continuing := newMockHandler(t, ctrl)
	continuing.EXPECT().Invoke(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _, _ any) (any, error) {
			return "ok", ctx.Err()
		},
	)
	continuing.EXPECT().NormalizeResponse("ok").AnyTimes().Return("ok", nil)
	continueCase := newRunnerPolicyTestCase("unrelated")
	continueCase.Steps[0].Handler = continuing
	continueCase.Assert = newRunnerAssert(testStatusOK, "", "ok", "")
	inspector := NewMockErrorInspector(ctrl)

	// Act.
	var continueErr error
	var unrelated sync.WaitGroup
	unrelated.Go(func() {
		defer close(continueDone)
		select {
		case <-started:
			close(continueStarting)
		case <-time.After(5 * time.Second):
			t.Error("the fail-fast sibling did not start")
			return
		}
		continueErr = executeCases(t, []Case[any]{continueCase}, continueFactory, inspector, continueConfig)
	})
	err := executeCases(t, cases, factory, inspector, config)
	unrelated.Wait()

	// Assert.
	require.ErrorIs(t, err, firstErr)
	require.Equal(t, int32(2), harnesses.Load())
	require.NoError(t, continueErr)
	select {
	case cancelErr := <-canceled:
		require.ErrorIs(t, cancelErr, context.Canceled)
	default:
		t.Error("the active case did not observe fail-fast cancellation")
	}
}

// runParallelismTestGroup runs cases with an action whose lifetime is controlled by run.
func runParallelismTestGroup(t *testing.T, count int, run func(), options ...RunCasesOption) {
	t.Helper()

	ctrl := gomock.NewController(t)
	lifecycle := NewMockSuiteLifecycle[struct{}](ctrl)
	lifecycle.EXPECT().SetupSuite(gomock.Any()).Return(struct{}{}, nil)
	lifecycle.EXPECT().TeardownSuite(gomock.Any(), struct{}{}).Return(nil)
	factory := NewMockSuiteCaseHarnessFactory[struct{}, any](ctrl)
	factory.EXPECT().NewCaseHarness(gomock.Any(), struct{}{}).Times(count).Return(nil)
	handler := newMockHandler(t, ctrl)
	handler.EXPECT().Invoke(gomock.Any(), gomock.Any(), gomock.Any()).Times(count).DoAndReturn(
		func(_ context.Context, _, _ any) (any, error) {
			run()
			return "ok", nil
		},
	)
	handler.EXPECT().NormalizeResponse("ok").AnyTimes().Return("ok", nil)

	cases := make([]Case[any], 0, count)
	for i := range count {
		testCase := newRunnerPolicyTestCase("case-" + strconv.Itoa(i+1))
		testCase.Steps[0].Handler = handler
		testCase.Assert = newRunnerAssert(testStatusOK, "", "ok", "")
		cases = append(cases, testCase)
	}
	RunCases(t, cases, lifecycle, factory, options...)
}
