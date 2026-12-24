package httpkit

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sseFixture invokes a registered stream preset using fixture JSON.
func sseFixture[C any](ctx context.Context, registry itestkit.MapRegistry[C], harness C, name, fixture string) (any, error) {
	handler, err := registry.Resolve(name)
	if err != nil {
		return nil, err
	}
	request, err := handler.DecodeRequest(jsontext.Value(fixture))
	if err != nil {
		return nil, err
	}
	response, err := handler.Invoke(ctx, harness, request)
	if err != nil {
		return nil, err
	}
	return handler.NormalizeResponse(response)
}

// streamServer creates a real server with a flushed SSE handshake and fixture-controlled frames.
func streamServer(t *testing.T, events func(http.ResponseWriter, *http.Request), state http.HandlerFunc) *liveHarness {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/state" {
			state(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
		w.(http.Flusher).Flush()
		events(w, r)
	}))
	t.Cleanup(server.Close)
	return &liveHarness{base: server.URL, client: nil, jar: nil, streams: NewSSEStreams(t), secret: nil}
}

// awaitSignal makes tests fail instead of hanging when a required transport milestone is missing.
func awaitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server milestone")
	}
}

// openFixture names a stream backed by the common loopback endpoint.
const openFixture = `{"name":"feed","request":{"method":"GET","path":"/events"}}`

// TestSSEAcrossActions verifies that completing a deadline-bearing step does not kill its stream.
func TestSSEAcrossActions(t *testing.T) {
	t.Parallel()
	// Arrange
	emit := make(chan struct{})
	disconnected := make(chan struct{})
	h := streamServer(t, func(w http.ResponseWriter, r *http.Request) {
		defer close(disconnected)
		select {
		case <-emit:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, ": keepalive\r\n\r\nevent: skip\r\ndata: 1\r\n\r\nevent: update\r\nid: 9\r\ndata: {\"ready\":\r\ndata: true}\r\n\r\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}, nil)
	h.client = &http.Client{Transport: nil, CheckRedirect: nil, Jar: nil, Timeout: time.Nanosecond}
	registry, err := NewRegistry[*liveHarness](nil)
	require.NoError(t, err)
	ctx, finish := context.WithTimeout(t.Context(), time.Second)
	defer finish()
	// Act
	_, err = sseFixture(ctx, registry, h, OpenSSEHandlerName, openFixture)
	require.NoError(t, err)
	finish()
	close(emit)
	readCtx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	got, err := sseFixture(readCtx, registry, h, ReadSSEHandlerName, `{"name":"feed","count":1,"event":"update","match":{"ready":true}}`)
	// Assert
	require.NoError(t, err)
	assertResponse(t, []any{map[string]any{"event": "update", "id": "9", "data": map[string]any{"ready": true}}}, got)
	for range 2 {
		_, err = sseFixture(t.Context(), registry, h, CloseSSEHandlerName, `{"name":"feed"}`)
		require.NoError(t, err)
	}
	awaitSignal(t, disconnected)
	assert.Equal(t, time.Nanosecond, h.client.Timeout)
}

// TestSSEEndOfStream distinguishes a clean end, truncated frame and text/JSON decoding.
func TestSSEEndOfStream(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, wire, options string
		count               int
		value               any
		wantError           string
	}{
		{"clean EOF", "data: 123\n\n", `,"allow_eof":true`, 2, itestkit.JSONNumber("123"), ""},
		{"disallowed EOF", "data: 123\n\n", "", 2, nil, "EOF"},
		{"truncated", "data: 123\n\ndata: 456\n", `,"allow_truncation":true`, 2, itestkit.JSONNumber("123"), ""},
		{"EOF flag does not permit truncation", "data: 123\n\ndata: 456", `,"allow_eof":true`, 2, nil, "truncated SSE frame"},
		{"text", "data: true\n\n", `,"data_format":"text"`, 1, "true", ""},
		{"invalid JSON", "data: not json\n\n", "", 1, nil, "decode SSE event data"},
		{"empty JSON is not EOF", "data:\n\n", `,"allow_eof":true`, 1, nil, "decode SSE event data"},
		{"empty text is an event", "data:\n\n", `,"allow_eof":true,"data_format":"text"`, 1, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			h := streamServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, tc.wire) }, nil)
			reg, err := NewRegistry[*liveHarness](nil)
			require.NoError(t, err)
			_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
			require.NoError(t, err)
			// Act
			got, err := sseFixture(t.Context(), reg, h, ReadSSEHandlerName, fmt.Sprintf(`{"name":"feed","count":%d%s}`, tc.count, tc.options))
			// Assert
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			assertResponse(t, []any{map[string]any{"event": "message", "data": tc.value}}, got)
			if tc.count > 1 {
				_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
				require.NoError(t, err)
			}
		})
	}
}

// TestSSETimeoutAndReopen verifies that an expired operation cannot cancel a later generation.
func TestSSETimeoutAndReopen(t *testing.T) {
	t.Parallel()
	// Arrange
	disconnected := make(chan struct{})
	emit := make(chan struct{})
	var connections atomic.Int32
	h := streamServer(t, func(w http.ResponseWriter, r *http.Request) {
		if connections.Add(1) == 1 {
			<-r.Context().Done()
			close(disconnected)
			return
		}
		select {
		case <-emit:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "data: true\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}, nil)
	reg, err := NewRegistry[*liveHarness](nil)
	require.NoError(t, err)
	_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
	require.NoError(t, err)
	_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
	require.Error(t, err)
	// Act
	_, err = sseFixture(t.Context(), reg, h, ReadSSEHandlerName, `{"name":"feed","count":1,"timeout_ms":20}`)
	// Assert
	require.ErrorIs(t, err, context.DeadlineExceeded)
	awaitSignal(t, disconnected)
	_, err = sseFixture(t.Context(), reg, h, CloseSSEHandlerName, `{"name":"feed"}`)
	require.NoError(t, err)
	_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
	require.NoError(t, err)
	close(emit)
	result, err := sseFixture(t.Context(), reg, h, ReadSSEHandlerName, `{"name":"feed","count":1}`)
	require.NoError(t, err)
	assertResponse(t, []any{map[string]any{"event": "message", "data": true}}, result)
}

// TestWaitForHTTPState checks selective wakeups, the last timeout diff, and permanent fail-fast.
func TestWaitForHTTPState(t *testing.T) {
	t.Parallel()
	// Arrange
	firstObservation := make(chan struct{})
	var calls atomic.Int32
	var badRequests atomic.Int32
	h := streamServer(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-firstObservation:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "event: ignored\ndata: true\n\nevent: update\ndata: {\"kind\":\"wrong\"}\n\nevent: update\ndata: {\"kind\":\"ready\"}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("invalid") {
			badRequests.Add(1)
		}
		count := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"ready":%t,"version":%d}`, count > 1, count)
		if count == 1 {
			close(firstObservation)
		}
	})
	reg, err := NewRegistry[*liveHarness](nil)
	require.NoError(t, err)
	_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	// Act
	got, err := sseFixture(ctx, reg, h, WaitForHTTPStateHandlerName, `{"stream":"feed","event":"update","event_match":{"kind":"ready"},
 "request":{"method":"GET","path":"/state"},"expect":{"body":{"ready":true}}}`)
	// Assert
	require.NoError(t, err)
	assertResponse(t, map[string]any{"status": 200, "body": map[string]any{"ready": true, "version": 2}}, got)
	for _, fixture := range []string{
		`{"stream":"feed","request":{"method":"GET","path":"/state","raw_query":"invalid"},"expect":{"body":{"$matches":"["}}}`,
		`{"stream":"feed","request":{"method":"GET","path":"/state","raw_query":"invalid"},"expect":{"$present":true}}`,
		`{"stream":"feed","request":{"method":"GET","path":"/state","auth":"unknown"},"expect":{}}`,
		`{"stream":"missing","request":{"method":"GET","path":"/state"},"expect":{}}`,
	} {
		_, err = sseFixture(t.Context(), reg, h, WaitForHTTPStateHandlerName, fixture)
		require.Error(t, err)
		require.NotErrorIs(t, err, context.DeadlineExceeded)
	}
	assert.Zero(t, badRequests.Load())
	assert.EqualValues(t, 2, calls.Load())
	_, err = sseFixture(t.Context(), reg, h, WaitForHTTPStateHandlerName, `{"stream":"feed","timeout_ms":40,"request":{"method":"GET","path":"/state"},"expect":{"body":{"ready":false}}}`)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Contains(t, err.Error(), "$.body.ready")
}

// TestSSEHandshakeTimeout verifies that cancellation before headers frees the name and the server request.
func TestSSEHandshakeTimeout(t *testing.T) {
	t.Parallel()
	// Arrange
	received := make(chan struct{})
	disconnected := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/slow") {
			close(received)
			<-r.Context().Done()
			close(disconnected)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
	}))
	t.Cleanup(server.Close)
	h := &liveHarness{base: server.URL, client: nil, jar: nil, streams: NewSSEStreams(t), secret: nil}
	reg, err := NewRegistry[*liveHarness](nil)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	// Act
	go func() {
		_, err := sseFixture(ctx, reg, h, OpenSSEHandlerName, strings.Replace(openFixture, "/events", "/slow", 1))
		result <- err
	}()
	awaitSignal(t, received)
	cancel()
	// Assert
	require.ErrorIs(t, <-result, context.Canceled)
	awaitSignal(t, disconnected)
	_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
	require.NoError(t, err)
}
