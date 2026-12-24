package httpkit

import (
	"embed"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

// runnerFixtures holds real JSONC inputs for action and await validation.
//
//go:embed testdata/*/*.jsonc
var runnerFixtures embed.FS

// runnerHarnessFactory configures one stream store per core case.
type runnerHarnessFactory struct{ base string }

// harnessFactoryContract checks the core harness factory interface.
var _ itestkit.SuiteCaseHarnessFactory[struct{}, *liveHarness] = runnerHarnessFactory{}

// NewCaseHarness constructs per-case live HTTP state.
func (f runnerHarnessFactory) NewCaseHarness(t *testing.T, _ struct{}) *liveHarness {
	return &liveHarness{base: f.base, client: nil, jar: nil, streams: NewSSEStreams(t), secret: nil}
}

// TestSSEActionsThroughCore runs both restricted handlers on real action steps.
func TestSSEActionsThroughCore(t *testing.T) {
	t.Parallel()
	// Arrange
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/events" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ready":true}`)
	}))
	t.Cleanup(server.Close)
	registry, err := NewRegistry[*liveHarness](nil)
	require.NoError(t, err)
	cases, err := itestkit.LoadCases(runnerFixtures, "testdata/action", registry)
	require.NoError(t, err)
	// Act and assert: the core checks the full fixture response.
	itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), runnerHarnessFactory{base: server.URL})
}

// TestSSEAwaitRejectedOnLoad checks both restrictions through the JSONC loader.
func TestSSEAwaitRejectedOnLoad(t *testing.T) {
	t.Parallel()
	// Arrange
	registry, err := NewRegistry[*liveHarness](nil)
	require.NoError(t, err)
	for dir, name := range map[string]string{"await-open": OpenSSEHandlerName, "await-wait": WaitForHTTPStateHandlerName} {
		// Act
		_, err := itestkit.LoadCases(runnerFixtures, "testdata/"+dir, registry)
		// Assert
		require.ErrorContains(t, err, name)
		require.ErrorContains(t, err, "does not support await")
	}
}

// TestSSEAwaitRejectedInRunner checks both restrictions on Go-constructed cases.
func TestSSEAwaitRejectedInRunner(t *testing.T) {
	t.Parallel()
	const childKey = "ITESTKIT_HTTPKIT_AWAIT_CHILD"
	if name := os.Getenv(childKey); name != "" {
		// Arrange: omit a usable request and transport so validation must precede invocation.
		registry, err := NewRegistry[*liveHarness](nil)
		require.NoError(t, err)
		handler, err := registry.Resolve(name)
		require.NoError(t, err)
		step := itestkit.Step[*liveHarness]{ID: "poll", Kind: itestkit.StepKindAwait, HandlerName: name, Handler: handler, Request: nil,
			Retry: &itestkit.AwaitRetry{TimeoutMS: 100, IntervalMS: 1, MaxAttempts: 1}}
		fixture := itestkit.Case[*liveHarness]{Name: "constructed await", SourcePath: "", Description: "", Labels: nil, SuccessCode: "OK",
			Steps: []itestkit.Step[*liveHarness]{step}, Assert: itestkit.Assert{}}
		// Act: RunCases reports failure through testing.T.
		itestkit.RunCases(t, []itestkit.Case[*liveHarness]{fixture}, itestkit.NoopLifecycle(), runnerHarnessFactory{base: ""})
		return
	}
	// Arrange
	binary, err := os.Executable()
	require.NoError(t, err)
	for _, name := range []string{OpenSSEHandlerName, WaitForHTTPStateHandlerName} {
		command := exec.CommandContext(t.Context(), binary, "-test.run=^TestSSEAwaitRejectedInRunner$")
		command.Env = append(command.Environ(), fmt.Sprintf("%s=%s", childKey, name))
		// Act
		result, err := command.CombinedOutput()
		// Assert
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit, "%s", result)
		require.Equal(t, 1, exit.ExitCode(), "%s", result)
		require.Contains(t, string(result), name+" does not support await")
		require.NotContains(t, string(result), "retry exhausted")
	}
}

// TestNewRegistry_RejectsDuplicateHandlerName ensures custom handlers cannot overwrite presets.
func TestNewRegistry_RejectsDuplicateHandlerName(t *testing.T) {
	t.Parallel()
	// Arrange
	custom := map[string]itestkit.Handler[*liveHarness]{
		CallHTTPHandlerName: CallHandler[*liveHarness]{},
	}

	// Act
	_, duplicateErr := NewRegistry[*liveHarness](custom)
	distinctReg, distinctErr := NewRegistry[*liveHarness](map[string]itestkit.Handler[*liveHarness]{
		"CustomStep": CallHandler[*liveHarness]{},
	})

	// Assert
	require.ErrorContains(t, duplicateErr, CallHTTPHandlerName)
	require.NoError(t, distinctErr)
	_, err := distinctReg.Resolve("CustomStep")
	require.NoError(t, err)
}
