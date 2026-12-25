package httpkit

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLiveHTTP1Chunked checks that the capture reports chunking without inventing a length.
func TestLiveHTTP1Chunked(t *testing.T) {
	t.Parallel()
	// Arrange
	const entity = " chunked \n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "HTTP/1.1", r.Proto)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.(http.Flusher).Flush()
		_, err := io.WriteString(w, entity)
		assert.NoError(t, err)
	}))
	t.Cleanup(server.Close)
	harness := &liveHarness{base: server.URL, client: nil, jar: nil, streams: nil, secret: nil}
	handler := NewCallHandler[*liveHarness](WithCaptureMediaType())
	// Act
	got, err := callFixture(t.Context(), handler, harness, `{"method":"GET","path":"/","wire":{}}`)
	// Assert
	require.NoError(t, err)
	assertResponse(t, map[string]any{"status": 200, "body": entity, "media_type": "text/plain", "wire": map[string]any{
		"transfer_encoding": []string{"chunked"}, "content_encoding": "", "decoded_sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(entity))),
	}}, got)
}

// TestLiveRawRequest checks literal query bytes at signing and receipt on both transports.
func TestLiveRawRequest(t *testing.T) {
	t.Parallel()
	// Arrange
	const rawQuery = "q=%2b+%20&&first&x=%#hash&flag=1"
	receiver := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/caf%C3%A9/%2F/a%2Fb", r.URL.EscapedPath())
		assert.Equal(t, "/café///a/b", r.URL.Path)
		assert.Equal(t, rawQuery, r.URL.RawQuery)
		assert.Equal(t, "/caf%C3%A9/%2F/a%2Fb?"+rawQuery, r.RequestURI)
		entity, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, []byte{0xff, 0x00, 0x01}, entity)
		w.WriteHeader(http.StatusNoContent)
	})
	server := httptest.NewServer(receiver)
	t.Cleanup(server.Close)
	for _, harness := range []any{
		&liveHarness{base: server.URL, client: nil, jar: nil, streams: nil, secret: nil},
		newGeneratedHarness(t, receiver, nil),
	} {
		signed := false
		h := NewCallHandler[any](WithAuthScheme("observe", func(_ context.Context, _ any, r *http.Request, _ []byte) error {
			signed = true
			assert.Equal(t, rawQuery, r.URL.RawQuery)
			assert.Empty(t, r.URL.Fragment)
			return nil
		}))
		// Act
		got, err := callFixture(t.Context(), h, harness, `{"method":"POST","path":"/café/%2F/{value}","auth":"observe",
  "path_params":{"value":"a/b"},"raw_query":"q=%2b+%20&&first&x=%#hash&flag=1","raw_body_base64":"/wAB"}`)
		// Assert
		require.NoError(t, err)
		assert.True(t, signed)
		assertResponse(t, map[string]any{"status": http.StatusNoContent}, got)
		signed = false
		_, err = callFixture(t.Context(), h, harness, `{"method":"GET","path":"/","auth":"observe","raw_query":"q=x\u000a"}`)
		require.Error(t, err)
		assert.False(t, signed)
	}
}
