package itestkit

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// errAwaitNotSupported identifies the handler's step kind rejection.
var errAwaitNotSupported = errors.New("handler does not support await")

// withStepKindMock adds a mock validator to an otherwise ordinary handler.
func withStepKindMock(t *testing.T, handler Handler[any], kind StepKind, result error) Handler[any] {
	t.Helper()
	validator := NewMockStepKindValidator(gomock.NewController(t))
	validator.EXPECT().ValidateStepKind(kind).Return(result)
	return struct {
		Handler[any]
		StepKindValidator
	}{Handler: handler, StepKindValidator: validator}
}

// TestStepKindValidationOnLoad rejects an await before decoding its request.
func TestStepKindValidationOnLoad(t *testing.T) {
	t.Parallel()
	// Arrange
	registry := NewMapRegistry(map[string]Handler[any]{
		"restricted": withStepKindMock(t, NewMockHandler[any](gomock.NewController(t)), StepKindAwait, errAwaitNotSupported),
	})
	fixture := v2Fixture(`{"name":"restricted await","steps":[
		{"id":"poll","kind":"await","handler":"restricted","request":null,"retry":{"timeout_ms":10,"interval_ms":1},
		 "expect_error":{"code":"ERROR"}}]}`)

	// Act
	_, err := LoadCases(fixture, ".", registry, WithStatusCodec(newMockStatusCodec(t, gomock.NewController(t))))

	// Assert
	require.ErrorIs(t, err, errAwaitNotSupported)
	require.ErrorContains(t, err, "restricted")
}

// TestStepKindValidationInRunCases confirms that an illegal Go-constructed await fails before invoking or inspecting.
func TestStepKindValidationInRunCases(t *testing.T) {
	t.Parallel()
	const childEnv = "ITESTKIT_TEST_STEP_KIND_CHILD"
	if os.Getenv(childEnv) == "1" {
		// Arrange
		ctrl := gomock.NewController(t)
		calls := 0
		t.Cleanup(func() { require.Zero(t, calls, "unexpected invocation") })
		testCase := newRunnerPolicyTestCase("restricted await")
		step := &testCase.Steps[0]
		step.Kind = StepKindAwait
		step.Retry = &AwaitRetry{TimeoutMS: 100, IntervalMS: 1, MaxAttempts: 2}
		handler := JSONHandler(func(context.Context, any, any) (any, error) {
			calls++
			return nil, errAwaitNotSupported
		})
		step.Handler = withStepKindMock(t, handler, StepKindAwait, errAwaitNotSupported)
		step.expectError = &errorExpectation{code: "ERROR", messageContains: ""}
		inspector := NewMockErrorInspector(ctrl)

		// Act: RunCases marks its testing.T failed on rejection.
		RunCases(t, []Case[any]{testCase}, NoopLifecycle(), newV2Harness(t), WithErrorInspector(inspector))
		return
	}

	// Arrange: run the deliberately failing case in a separate test process.
	binary, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestStepKindValidationInRunCases$")
	cmd.Env = append(cmd.Environ(), childEnv+"=1")

	// Act
	output, err := cmd.CombinedOutput()

	// Assert
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit, "%s", output)
	require.Equal(t, 1, exit.ExitCode(), "%s", output)
	require.Contains(t, string(output), errAwaitNotSupported.Error())
	require.NotContains(t, string(output), "retry exhausted")
	require.NotContains(t, string(output), "unexpected invocation")
	require.NotContains(t, string(output), "Unexpected call")
}

// TestStepKindValidationAllowsAction confirms a parent deadline does not make an action an await.
func TestStepKindValidationAllowsAction(t *testing.T) {
	t.Parallel()
	// Arrange
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	testCase := newRunnerPolicyTestCase("restricted action")
	handler := JSONHandler(func(ctx context.Context, _ any, _ any) (string, error) {
		_, hasDeadline := ctx.Deadline()
		require.True(t, hasDeadline)
		return "allowed", nil
	})
	testCase.Steps[0].Handler = withStepKindMock(t, handler, StepKindAction, nil)
	testCase.Assert.Response = "allowed"

	// Act
	err := runCase(ctx, t, testCase, newMockHarnessFactoryForV2(t), nil, defaultRunCasesConfig())

	// Assert
	require.NoError(t, err)
}
