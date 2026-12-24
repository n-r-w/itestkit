package httpkit

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// readFunc adapts a fixture-controlled read to io.Reader.
type readFunc func([]byte) (int, error)

// readFuncContract verifies the fixture reader adapter satisfies io.Reader.
var _ io.Reader = (*readFunc)(nil)

// Read delegates to the fixture.
func (f readFunc) Read(p []byte) (int, error) { return f(p) }

// fixtureBody exposes closure separately from its reader.
type fixtureBody struct {
	io.Reader
	close func() error
}

// fixtureBodyContracts verify that reads and closure can be controlled independently.
var (
	_ io.Reader     = (*fixtureBody)(nil)
	_ io.Closer     = (*fixtureBody)(nil)
	_ io.ReadCloser = (*fixtureBody)(nil)
)

// Close delegates to the fixture's close callback.
func (b *fixtureBody) Close() error { return b.close() }

// TestHTTPResponseBodyOwnership preserves both the primary failure and the single close failure.
func TestHTTPResponseBodyOwnership(t *testing.T) {
	t.Parallel()
	for _, failRead := range []bool{true, false} {
		name := "normalization failure"
		if failRead {
			name = "read failure"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			primaryErr := errors.New(name)
			closeErr := errors.New("fixture close failure")
			closes := 0
			var reader io.Reader = strings.NewReader("fixture")
			normalizer := NewMockBodyNormalizer(gomock.NewController(t))
			if failRead {
				reader = readFunc(func([]byte) (int, error) { return 0, primaryErr })
			} else {
				normalizer.EXPECT().NormalizeHTTPBody(gomock.Any()).Return(nil, false, primaryErr)
			}
			body := &fixtureBody{Reader: reader, close: func() error { closes++; return closeErr }}
			h := transportHarness(t, func(*http.Request) (*http.Response, error) {
				return fixtureResponse(http.StatusOK, "text/plain", body), nil
			})
			// Act
			_, err := callFixture(t.Context(), NewCallHandler[*liveHarness](WithBodyNormalizer(normalizer)), h, `{"method":"GET","path":"/"}`)
			// Assert
			require.ErrorIs(t, err, primaryErr)
			require.ErrorIs(t, err, closeErr)
			assert.Equal(t, 1, closes)
		})
	}
}

// TestSSERejectedHandshakeBodyOwnership checks closure and name reuse after a rejected handshake.
func TestSSERejectedHandshakeBodyOwnership(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, mediaType string
		status          int
	}{
		{"wrong status", eventStreamMediaType, http.StatusBadRequest},
		{"wrong media type", "text/plain", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			closeErr := errors.New("fixture close failure")
			closes := 0
			body := &fixtureBody{Reader: strings.NewReader("rejected"), close: func() error { closes++; return closeErr }}
			h := transportHarness(t, func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/reject" {
					return fixtureResponse(tc.status, tc.mediaType, body), nil
				}
				return fixtureResponse(http.StatusOK, eventStreamMediaType, http.NoBody), nil
			})
			reg, err := NewRegistry[*liveHarness](nil)
			require.NoError(t, err)
			// Act
			_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, `{"name":"feed","request":{"method":"GET","path":"/reject"}}`)
			// Assert
			require.ErrorContains(t, err, "invalid SSE handshake")
			require.ErrorIs(t, err, closeErr)
			assert.Equal(t, 1, closes)
			_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
			require.NoError(t, err)
		})
	}
}

// TestSSECloseWhileReading leaves the replacement readable after the old ReadSSE finally unwinds.
func TestSSECloseWhileReading(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		reading := make(chan struct{})
		gate, release := context.WithCancel(t.Context())
		defer release()
		closes := 0
		body := &fixtureBody{Reader: readFunc(func([]byte) (int, error) {
			close(reading)
			<-gate.Done()
			return 0, io.ErrUnexpectedEOF
		}), close: func() error { closes++; return nil }}
		h := transportHarness(t, func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/blocked" {
				return fixtureResponse(http.StatusOK, eventStreamMediaType, body), nil
			}
			return fixtureResponse(http.StatusOK, eventStreamMediaType, io.NopCloser(strings.NewReader("data: true\n\n"))), nil
		})
		reg, err := NewRegistry[*liveHarness](nil)
		require.NoError(t, err)
		_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, `{"name":"feed","request":{"method":"GET","path":"/blocked"}}`)
		require.NoError(t, err)
		result := make(chan error, 1)
		const readFixture = `{"name":"feed","count":1}`
		// Act
		go func() {
			_, err := sseFixture(t.Context(), reg, h, ReadSSEHandlerName, readFixture)
			result <- err
		}()
		awaitSignal(t, reading)
		_, err = sseFixture(t.Context(), reg, h, CloseSSEHandlerName, `{"name":"feed"}`)
		require.NoError(t, err)
		assert.Equal(t, 1, closes)
		_, err = sseFixture(t.Context(), reg, h, OpenSSEHandlerName, openFixture)
		require.NoError(t, err)
		release()
		// Assert
		require.ErrorIs(t, <-result, context.Canceled)
		assert.Equal(t, 1, closes)
		got, err := sseFixture(t.Context(), reg, h, ReadSSEHandlerName, readFixture)
		require.NoError(t, err)
		assertResponse(t, []any{map[string]any{"event": "message", "data": true}}, got)
	})
}
