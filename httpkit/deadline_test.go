package httpkit

import (
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestSSEDeadlineAtFrameCompletion makes the server flush as the read deadline fires.
func TestSSEDeadlineAtFrameCompletion(t *testing.T) {
	t.Parallel()
	// Arrange
	emit := make(chan struct{})
	oldClosed := make(chan struct{})
	var connections atomic.Int32
	h := streamServer(t, func(w http.ResponseWriter, r *http.Request) {
		if connections.Add(1) == 1 {
			defer close(oldClosed)
			// The deadline drives both the final write and stream cancellation.
			select {
			case <-emit:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = io.WriteString(w, "data: true\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}, nil)
	reg, err := NewRegistry[*liveHarness](nil)
	require.NoError(t, err)
	// Use the case context for the handshake; only the read races its deadline.
	_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
	require.NoError(t, err)
	ctx, expire := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer expire()
	context.AfterFunc(ctx, func() { close(emit) })
	// Act
	_, err = sseFixture(ctx, reg, h, ReadSSEHandlerName, `{"name":"feed","count":1}`)
	// Assert
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NotErrorIs(t, err, context.Canceled)
	_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
	require.NoError(t, err)
	awaitSignal(t, oldClosed)
	got, err := sseFixture(t.Context(), reg, h, ReadSSEHandlerName, `{"name":"feed","count":1}`)
	require.NoError(t, err)
	assertResponse(t, []any{map[string]any{"event": "message", "data": true}}, got)
}

// TestWaitDeadlineDuringHTTP proves the same overall deadline also bounds an HTTP observation.
func TestWaitDeadlineDuringHTTP(t *testing.T) {
	t.Parallel()
	// Arrange
	stateClosed := make(chan struct{})
	h := streamServer(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done(); close(stateClosed) })
	reg, err := NewRegistry[*liveHarness](nil)
	require.NoError(t, err)
	_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
	require.NoError(t, err)
	// Act
	_, err = sseFixture(t.Context(), reg, h, WaitForHTTPStateHandlerName, `{"stream":"feed","timeout_ms":100,
  "request":{"method":"GET","path":"/state"},"expect":{}}`)
	// Assert
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NotErrorIs(t, err, context.Canceled)
	awaitSignal(t, stateClosed)
}
