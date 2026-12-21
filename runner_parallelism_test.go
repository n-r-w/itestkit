package itestkit

import (
	"context"
	"errors"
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

	require.Equal(t, 3, NewParallelismLimiter(3).Limit())
	require.Equal(t, DefaultParallelCasesLimit, NewParallelismLimiter(0).Limit())
	require.Equal(t, DefaultParallelCasesLimit, NewParallelismLimiter(-1).Limit())
}

// TestRunCases_SharedParallelismLimiter checks one cap across concurrent fail-fast and continue runs.
func TestRunCases_SharedParallelismLimiter(t *testing.T) {
	t.Parallel()

	// Arrange.
	const limit, casesPerGroup = 2, 4
	limiter := NewParallelismLimiter(limit)
	started := make(chan struct{}, 2*casesPerGroup)
	release := make(chan struct{})
	var active, peak atomic.Int32
	t.Cleanup(func() {
		// Assert after both parallel subtests finish.
		<-release
		require.Equal(t, int32(limit), peak.Load())
		require.Zero(t, active.Load())
	})

	// Keep the first cases active while both runners try to launch more work.
	go func() {
		defer close(release)
		timeout := time.After(5 * time.Second)
		for range limit {
			select {
			case <-started:
			case <-timeout:
				t.Error("case capacity was not reached")
				return
			}
		}
		select {
		case <-started:
			t.Error("a case started while the shared limiter was full")
		case <-time.After(25 * time.Millisecond):
		}
	}()

	// Act.
	for _, group := range []string{"fail-fast", "continue"} {
		t.Run(group, func(t *testing.T) {
			t.Parallel()
			local := WithParallelismLimit(casesPerGroup)
			shared := WithParallelismLimiter(limiter)
			options := []RunCasesOption{local, shared}
			if group == "continue" {
				options = []RunCasesOption{shared, local, WithContinueOnFailure()}
			}
			runParallelismTestGroup(t, casesPerGroup, func() {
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
}

// TestExecuteCases_SharedLimiterFailFastStopsAdmission stresses a queued case with one shared slot.
func TestExecuteCases_SharedLimiterFailFastStopsAdmission(t *testing.T) {
	t.Parallel()

	// Arrange.
	limiter := NewParallelismLimiter(1)
	option := WithParallelismLimiter(limiter)
	config := applyRunCasesOptions([]RunCasesOption{option})
	ctrl := gomock.NewController(t)
	factory := NewMockHarnessFactory[any](ctrl)
	var harnesses atomic.Int32
	factory.EXPECT().New(gomock.Any()).AnyTimes().DoAndReturn(func(*testing.T) any {
		harnesses.Add(1)
		return nil
	})
	firstErr := errors.New("action failed")
	failing := newMockHandler(t, ctrl)
	failing.EXPECT().Invoke(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().Return(nil, firstErr)
	cases := []Case[any, testStatus]{newRunnerPolicyTestCase("failing"), newRunnerPolicyTestCase("queued")}
	cases[0].Steps[0].Handler = failing
	inspector := NewMockErrorInspector[testStatus](ctrl)
	codec := newMockStatusCodec(t, ctrl)

	for attempt := range 200 {
		// Act.
		harnesses.Store(0)
		err := executeCases(t, cases, factory, inspector, codec, config)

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

	// Arrange.
	ctrl := gomock.NewController(t)
	factory := NewMockHarnessFactory[any](ctrl)
	var harnesses atomic.Int32
	factory.EXPECT().New(gomock.Any()).AnyTimes().DoAndReturn(func(*testing.T) any {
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
	cases := []Case[any, testStatus]{
		newRunnerPolicyTestCase("failing"), newRunnerPolicyTestCase("waiting"), newRunnerPolicyTestCase("queued"),
	}
	cases[0].Steps[0].Handler = failing
	cases[1].Steps[0].Handler = waiting
	config := applyRunCasesOptions([]RunCasesOption{option})
	continueConfig := applyRunCasesOptions([]RunCasesOption{option, WithContinueOnFailure()})
	continueFactory := NewMockHarnessFactory[any](ctrl)
	continueFactory.EXPECT().New(gomock.Any()).Return(nil)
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
	inspector := NewMockErrorInspector[testStatus](ctrl)
	codec := newMockStatusCodec(t, ctrl)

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
		continueErr = executeCases(t, []Case[any, testStatus]{continueCase}, continueFactory, inspector, codec, continueConfig)
	})
	err := executeCases(t, cases, factory, inspector, codec, config)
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

	cases := make([]Case[any, testStatus], 0, count)
	for i := range count {
		testCase := newRunnerPolicyTestCase("case-" + strconv.Itoa(i+1))
		testCase.Steps[0].Handler = handler
		testCase.Assert = newRunnerAssert(testStatusOK, "", "ok", "")
		cases = append(cases, testCase)
	}
	RunCases(t, cases, lifecycle, factory, NewMockErrorInspector[testStatus](ctrl), newMockStatusCodec(t, ctrl), options...)
}
