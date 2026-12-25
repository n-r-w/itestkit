package httpkit

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"testing/fstest"
	"time"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
)

// runnerFixtures holds real JSONC inputs for action and await validation.
//
//go:embed testdata/*/*.jsonc
var runnerFixtures embed.FS

// runnerHarnessFactory configures one stream store per core case.
type runnerHarnessFactory struct {
	// base supplies the live HTTP origin.
	base   string
	client *http.Client
}

// harnessFactoryContract checks the core harness factory interface.
var _ itestkit.SuiteCaseHarnessFactory[struct{}, *liveHarness] = runnerHarnessFactory{}

// NewCaseHarness constructs per-case live HTTP state.
func (f runnerHarnessFactory) NewCaseHarness(t *testing.T, _ struct{}) *liveHarness {
	return &liveHarness{base: f.base, client: f.client, jar: nil, streams: NewSSEStreams(t), secret: nil}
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
	itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), runnerHarnessFactory{base: server.URL, client: nil})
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
		itestkit.RunCases(t, []itestkit.Case[*liveHarness]{fixture}, itestkit.NoopLifecycle(), runnerHarnessFactory{})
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

// TestHTTPFixtureDecodeBoundary rejects malformed static and resolved requests before inspection or dispatch.
func TestHTTPFixtureDecodeBoundary(t *testing.T) {
	t.Parallel()
	const childKey = "ITESTKIT_HTTP_DECODE_CHILD"
	for _, tc := range []struct{ name, handler, request, diagnostic string }{
		{"call", CallHTTPHandlerName, `{"method":"POST","path":"/state","body":null,"raw_body":"bad"}`, "mutually exclusive"},
		{"path", CallHTTPHandlerName, `{"method":"GET","path":"/state/{missing}"}`, "path placeholder"},
		{"open", OpenSSEHandlerName, `{"name":"feed","request":{"method":"GET","path":"invalid"}}`, "path must start"},
		{"read", ReadSSEHandlerName, `{"name":"feed","count":1,"match":{"id":{"$matches":"["}}}`, "$matches"},
		{"close", CloseSSEHandlerName, `{"name":" "}`, "stream name"},
		{"wait request", WaitForHTTPStateHandlerName, `{"stream":"feed","request":{"method":"GET","path":"invalid"},"expect":{}}`, "path must start"},
		{"wait expect", WaitForHTTPStateHandlerName, `{"stream":"feed","request":{"method":"GET","path":"/state"},"expect":{"id":{"$matches":"["}}}`, "$matches"},
		{"wait event match", WaitForHTTPStateHandlerName, `{"stream":"feed","request":{"method":"GET","path":"/state"},"expect":{},"event_match":{"id":{"$matches":"["}}}`, "$matches"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			if os.Getenv(childKey) == tc.name {
				fixture := httpBoundaryFixture(tc.handler, tc.request, true)
				// Act and assert: the child reports the framework failure and checks its boundary counts.
				runHTTPDecodeBoundary(t, fixture, true, tc.diagnostic)
				return
			}
			if os.Getenv(childKey) != "" {
				t.Skip("different child case")
			}
			t.Run("static", func(t *testing.T) {
				// Act and assert: LoadCases rejects the fixture without running a case.
				runHTTPDecodeBoundary(t, httpBoundaryFixture(tc.handler, tc.request, false), false, tc.diagnostic)
			})
			binary, err := os.Executable()
			require.NoError(t, err)
			cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestHTTPFixtureDecodeBoundary$")
			cmd.Env = append(cmd.Environ(), childKey+"="+tc.name)

			// Act
			output, err := cmd.CombinedOutput()

			// Assert
			var exit *exec.ExitError
			require.ErrorAs(t, err, &exit, "%s", output)
			require.Equal(t, 1, exit.ExitCode(), "%s", output)
			require.Contains(t, string(output), "decode dynamic request")
			require.Contains(t, string(output), tc.diagnostic)
			require.NotContains(t, string(output), "retry exhausted")
			require.NotContains(t, string(output), "unexpected boundary calls")
		})
	}
}

// TestHTTPOperationErrorInspection keeps actual transport errors eligible for expect_error.
func TestHTTPOperationErrorInspection(t *testing.T) {
	t.Parallel()
	// Arrange
	fixture := httpBoundaryFixture(CallHTTPHandlerName, `{"method":"GET","path":"/state"}`, false)

	// Act and assert
	runHTTPDecodeBoundary(t, fixture, false, "")
}

// TestNewRegistrySkipsNilOption verifies a nil option does not interrupt preset construction.
func TestNewRegistrySkipsNilOption(t *testing.T) {
	t.Parallel()
	// Act
	registry, err := NewRegistry[any](nil, nil)

	// Assert
	require.NoError(t, err)
	_, err = registry.Resolve(CallHTTPHandlerName)
	require.NoError(t, err)
}

// httpBoundaryFixture builds an equivalent static or runtime-resolved HTTP fixture.
func httpBoundaryFixture(handler, request string, dynamic bool) string {
	var seed string
	kind, retry := "action", ""
	if dynamic {
		seed = `{"id":"seed","kind":"prepare","handler":"Echo","request":` + request + `},`
		request = `"{{steps.seed.response}}"`
		if handler == CallHTTPHandlerName || handler == ReadSSEHandlerName {
			kind, retry = "await", `,"retry":{"timeout_ms":100,"interval_ms":1,"max_attempts":3}`
		}
	}
	return fmt.Sprintf(`{"name":"HTTP decode boundary","steps":[%s{"id":"http","kind":%q,"handler":%q,"request":%s,"expect_error":{"code":"ERROR"}%s}]}`,
		seed, kind, handler, request, retry)
}

// runHTTPDecodeBoundary runs a real load/runner path with counters at the external boundaries.
func runHTTPDecodeBoundary(t *testing.T, fixture string, dynamic bool, diagnostic string) {
	t.Helper()
	requests, inspections := 0, 0
	want := 0
	if diagnostic == "" {
		want = 1
	}
	t.Cleanup(func() {
		require.Equal(t, want, requests, "unexpected boundary calls: transport")
		require.Equal(t, want, inspections, "unexpected boundary calls: inspector")
	})
	client := transportHarness(t, func(*http.Request) (*http.Response, error) {
		requests++
		return nil, errors.New("test transport failure")
	}).client
	status := httpBoundaryStatus{inspect: func() { inspections++ }}
	registry, err := NewRegistry(map[string]itestkit.Handler[*liveHarness]{"Echo": itestkit.JSONHandler(
		func(_ context.Context, _ *liveHarness, request any) (any, error) { return request, nil },
	)})
	require.NoError(t, err)
	fs := fstest.MapFS{"case.jsonc": &fstest.MapFile{Data: []byte(fixture), Mode: 0, ModTime: time.Time{}, Sys: nil}}
	cases, err := itestkit.LoadCases(fs, ".", registry, itestkit.WithStatusCodec(status))
	if !dynamic && diagnostic != "" {
		require.ErrorContains(t, err, diagnostic)
		return
	}
	require.NoError(t, err)
	itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), runnerHarnessFactory{base: "http://fixture.test", client: client},
		itestkit.WithErrorInspector(status))
}

// httpBoundaryStatus accepts generic operation errors and counts inspection attempts.
type httpBoundaryStatus struct{ inspect func() }

// httpBoundaryContracts keep the loader and runner on the same status vocabulary.
var (
	_ itestkit.StatusCodec    = httpBoundaryStatus{}
	_ itestkit.ErrorInspector = httpBoundaryStatus{}
)

// Parse accepts an HTTP boundary fixture code.
func (httpBoundaryStatus) Parse(code string) (string, error) { return code, nil }

// Success reports the fixture success code.
func (httpBoundaryStatus) Success() string { return "OK" }

// FromError classifies invocation errors under the generic fixture status.
func (s httpBoundaryStatus) FromError(err error) (string, string, bool) {
	s.inspect()
	return "ERROR", err.Error(), true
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
