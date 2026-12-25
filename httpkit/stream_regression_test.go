package httpkit

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fixtureTransport supplies boundary responses without a socket or wall-clock scheduling.
type fixtureTransport func(*http.Request) (*http.Response, error)

// RoundTrip runs the fixture for one outgoing request.
func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// transportHarness configures a live client around a controllable HTTP boundary.
func transportHarness(t *testing.T, roundTrip fixtureTransport) *liveHarness {
	t.Helper()
	return &liveHarness{base: "http://fixture.test", streams: NewSSEStreams(t), jar: nil, secret: nil,
		client: &http.Client{Transport: roundTrip, CheckRedirect: nil, Jar: nil, Timeout: 0}}
}

// fixtureResponse supplies only the response fields used by the client and presets.
func fixtureResponse(status int, mediaType string, body io.ReadCloser) *http.Response {
	resp := new(http.Response)
	resp.StatusCode = status
	resp.Header = http.Header{"Content-Type": {mediaType}}
	resp.Body = body
	resp.ContentLength = -1
	return resp
}

// TestSSETransportSelection rejects automatic dual capability before requests or stream mutations.
func TestSSETransportSelection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ preset, fixture string }{
		{OpenSSEHandlerName, openFixture},
		{ReadSSEHandlerName, `{"name":"feed","count":1}`},
		{CloseSSEHandlerName, `{"name":"feed"}`},
		{WaitForHTTPStateHandlerName, `{"stream":"feed","request":{"method":"GET","path":"/state"},"expect":{"status":200}}`},
	} {
		t.Run(tc.preset, func(t *testing.T) {
			t.Parallel()
			// Arrange
			calls := 0
			h := &dualHarness{liveHarness: transportHarness(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Path == "/state" {
					return fixtureResponse(http.StatusOK, "text/plain", http.NoBody), nil
				}
				return fixtureResponse(http.StatusOK, eventStreamMediaType, io.NopCloser(strings.NewReader("data: true\n\n"))), nil
			})}
			auto, err := NewRegistry[*dualHarness](nil)
			require.NoError(t, err)
			live, err := NewRegistry[*dualHarness](nil, WithLiveTransport())
			require.NoError(t, err)
			if tc.preset != OpenSSEHandlerName {
				_, err = sseFixture(t.Context(), live, h, OpenSSEHandlerName, openFixture)
				require.NoError(t, err)
			}
			before := calls
			// Act
			_, err = sseFixture(t.Context(), auto, h, tc.preset, tc.fixture)
			// Assert
			assert.Equal(t, before, calls)
			require.ErrorContains(t, err, "ambiguous HTTP transport")
			if tc.preset == CloseSSEHandlerName {
				// A second, idempotent close alone would not prove the stream survived.
				_, err = sseFixture(t.Context(), live, h, ReadSSEHandlerName, `{"name":"feed","count":1}`)
				require.NoError(t, err)
			}
			got, err := sseFixture(t.Context(), live, h, tc.preset, tc.fixture)
			require.NoError(t, err)
			if tc.preset == ReadSSEHandlerName {
				assertResponse(t, []any{map[string]any{"event": "message", "data": true}}, got)
			}
		})
	}
}

// TestSSEHandshakeCanceledBeforeDispatch verifies both pre-expired and signer-canceled handshakes.
func TestSSEHandshakeCanceledBeforeDispatch(t *testing.T) {
	t.Parallel()
	for _, preCanceled := range []bool{false, true} {
		name := "during signing"
		if preCanceled {
			name = "before preparation"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls, signing := 0, 0
			h := transportHarness(t, func(*http.Request) (*http.Response, error) {
				calls++
				return fixtureResponse(http.StatusOK, eventStreamMediaType, http.NoBody), nil
			})
			reg, err := NewRegistry[*liveHarness](nil, WithAuthScheme("cancel", func(context.Context, *liveHarness, *http.Request, []byte) error {
				signing++
				cancel()
				return nil
			}))
			require.NoError(t, err)
			wantSigning := 1
			if preCanceled {
				cancel()
				wantSigning = 0
			}
			// Act
			_, err = sseFixture(ctx, reg, h, OpenSSEHandlerName, `{"name":"feed","request":{"method":"POST","path":"/events","auth":"cancel"}}`)
			// Assert
			require.ErrorIs(t, err, context.Canceled)
			assert.Equal(t, wantSigning, signing)
			assert.Zero(t, calls)
			_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
			require.NoError(t, err)
		})
	}
}

// TestWaitCanceledBeforeDispatch closes the bound stream while preparing a state request.
func TestWaitCanceledBeforeDispatch(t *testing.T) {
	t.Parallel()
	// Arrange
	stateRequests := 0
	h := transportHarness(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/state" {
			stateRequests++
			return fixtureResponse(http.StatusOK, "text/plain", http.NoBody), nil
		}
		return fixtureResponse(http.StatusOK, eventStreamMediaType, http.NoBody), nil
	})
	reg, err := NewRegistry[*liveHarness](nil, WithAuthScheme("close", func(_ context.Context, h *liveHarness, _ *http.Request, _ []byte) error {
		return h.streams.closeNamed("feed")
	}))
	require.NoError(t, err)
	_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
	require.NoError(t, err)

	// Act
	_, err = sseFixture(t.Context(), reg, h, WaitForHTTPStateHandlerName,
		`{"stream":"feed","request":{"method":"POST","path":"/state","auth":"close"},"expect":{"status":200}}`)

	// Assert
	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, stateRequests)
}

// TestWaitStopsOnStreamClose checks that a blocked observation cannot outlive its stream generation.
func TestWaitStopsOnStreamClose(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		observing, release := make(chan struct{}), make(chan struct{})
		defer close(release)
		h := transportHarness(t, func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/state" {
				close(observing)
				select {
				case <-r.Context().Done():
				case <-release:
				}
				// Even a transport that returns a matching response on cancellation must not succeed.
				return fixtureResponse(http.StatusOK, "text/plain", http.NoBody), nil
			}
			return fixtureResponse(http.StatusOK, eventStreamMediaType, io.NopCloser(strings.NewReader("data: true\n\n"))), nil
		})
		reg, err := NewRegistry[*liveHarness](nil)
		require.NoError(t, err)
		_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
		require.NoError(t, err)
		result := make(chan error, 1)
		// Act
		go func() {
			_, err := sseFixture(t.Context(), reg, h, WaitForHTTPStateHandlerName, `{"stream":"feed","request":{"method":"GET","path":"/state"},"expect":{"status":200}}`)
			result <- err
		}()
		awaitSignal(t, observing)
		_, err = sseFixture(t.Context(), reg, h, CloseSSEHandlerName, `{"name":"feed"}`)
		require.NoError(t, err)
		_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
		require.NoError(t, err)
		synctest.Wait()
		// Assert
		select {
		case err := <-result:
			require.ErrorIs(t, err, context.Canceled)
		default:
			t.Fatal("the old observation was not canceled by closing its stream")
		}
		got, err := sseFixture(t.Context(), reg, h, ReadSSEHandlerName, `{"name":"feed","count":1}`)
		require.NoError(t, err)
		assertResponse(t, []any{map[string]any{"event": "message", "data": true}}, got)
	})
}

// TestWaitTimeoutAfterWakeup proves the second HTTP call shares the first call's budget and diff history.
func TestWaitTimeoutAfterWakeup(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, lastVersion string }{
		{"second observation stalls", "1"},
		{"last mismatch", "2"},
		{"late match", "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				calls := 0
				h := transportHarness(t, func(r *http.Request) (*http.Response, error) {
					if r.URL.Path == "/events" {
						// Keep the event connection open after the one wakeup.
						return fixtureResponse(http.StatusOK, eventStreamMediaType, io.NopCloser(io.MultiReader(
							strings.NewReader("event: ignored\ndata: false\n\nevent: wake\ndata: true\n\n"), readFunc(func([]byte) (int, error) {
								<-r.Context().Done()
								return 0, r.Context().Err()
							})))), nil
					}
					calls++
					body := `{"version":1}`
					switch {
					case calls == 1:
						time.Sleep(60 * time.Millisecond)
					case tc.name == "second observation stalls":
						<-r.Context().Done()
						return nil, r.Context().Err()
					case tc.name == "late match":
						<-r.Context().Done()
						body = `{"version":3}`
					default:
						body = `{"version":2}`
					}
					return fixtureResponse(http.StatusOK, "application/json", io.NopCloser(strings.NewReader(body))), nil
				})
				reg, err := NewRegistry[*liveHarness](nil)
				require.NoError(t, err)
				_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
				require.NoError(t, err)
				// Act
				start := time.Now()
				_, err = sseFixture(t.Context(), reg, h, WaitForHTTPStateHandlerName, `{"stream":"feed","event":"wake","timeout_ms":100,
  "request":{"method":"GET","path":"/state"},"expect":{"body":{"version":3}}}`)
				// Assert
				require.ErrorIs(t, err, context.DeadlineExceeded)
				assert.Equal(t, 100*time.Millisecond, time.Since(start))
				assert.Equal(t, 2, calls)
				require.ErrorContains(t, err, "HTTP attempts: 2")
				require.ErrorContains(t, err, "matching SSE wakeups: 1")
				require.ErrorContains(t, err, "$.body.version: value mismatch: expected 3, got "+tc.lastVersion)
			})
		})
	}
}
