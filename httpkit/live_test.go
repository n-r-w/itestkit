package httpkit

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// liveHarness supplies loopback transport and optional per-case state.
type liveHarness struct {
	base    string
	client  *http.Client
	jar     *CookieJar
	streams *SSEStreams
	secret  []byte
}

// HTTPBaseURL returns the current test server origin.
func (h *liveHarness) HTTPBaseURL() string { return h.base }

// HTTPClient supplies the optional client override.
func (h *liveHarness) HTTPClient() *http.Client { return h.client }

// HTTPCookieJar supplies fixture cookie state.
func (h *liveHarness) HTTPCookieJar() *CookieJar { return h.jar }

// HTTPSSEStreams supplies fixture stream state.
func (h *liveHarness) HTTPSSEStreams() *SSEStreams { return h.streams }

// dualHarness advertises both transports for ambiguity testing.
type dualHarness struct{ *liveHarness }

// HTTPHandler supplies a distinct in-process response.
func (*dualHarness) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
}

// callFixture invokes the concrete CallHTTP handler from raw JSON.
func callFixture[C any](ctx context.Context, h CallHandler[C], harness C, fixture string) (map[string]any, error) {
	req, err := h.DecodeRequest(jsontext.Value(fixture))
	if err != nil {
		return nil, err
	}
	raw, err := h.Invoke(ctx, harness, req)
	if err != nil {
		return nil, err
	}
	normalized, err := h.NormalizeResponse(raw)
	if err != nil {
		return nil, err
	}
	return normalized.(map[string]any), nil
}

// TestTransportSelection checks capability resolution, dynamic URLs, and live client boundaries.
func TestTransportSelection(t *testing.T) {
	t.Parallel()
	// Arrange
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			w.WriteHeader(http.StatusCreated)
			return
		}
		http.Redirect(w, r, "/target", http.StatusFound)
	}))
	t.Cleanup(server.Close)
	harness := &dualHarness{liveHarness: &liveHarness{base: "", client: nil, jar: NewCookieJar(), streams: nil, secret: nil}}
	const fixture = `{"method":"GET","path":"/"}`
	live := NewCallHandler[*dualHarness](WithLiveTransport())
	// Act and assert: one handler resolves the current base URL and client on every step.
	_, err := callFixture(t.Context(), NewCallHandler[*dualHarness](), harness, fixture)
	require.Error(t, err)
	_, err = callFixture(t.Context(), live, harness, fixture)
	require.Error(t, err)
	harness.base = server.URL
	got, err := callFixture(t.Context(), live, harness, fixture)
	require.NoError(t, err)
	assertResponse(t, map[string]any{"status": http.StatusFound, "body": "<a href=\"/target\">Found</a>."}, got)
	got, err = callFixture(t.Context(), NewCallHandler[*dualHarness](WithInProcessTransport()), harness, fixture)
	require.NoError(t, err)
	assertResponse(t, map[string]any{"status": http.StatusAccepted}, got)
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	harness.client = server.Client()
	harness.client.Jar = jar
	got, err = callFixture(t.Context(), live, harness, fixture)
	require.NoError(t, err)
	assertResponse(t, map[string]any{"status": http.StatusCreated}, got)
	_, err = callFixture(t.Context(), live, harness, `{"method":"GET","path":"/","use_cookies":true}`)
	require.Error(t, err)
	assert.Same(t, jar, harness.client.Jar)
}

// TestLiveRequestPipeline checks escaping, header precedence, cookie derivation and final-byte signing.
func TestLiveRequestPipeline(t *testing.T) {
	t.Parallel()
	// Arrange
	secret := []byte("fixture secret")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/seed" {
			w.Header().Set("Set-Cookie", "csrf=token; Path=/")
			return
		}
		assert.Equal(t, "/a%2Fb/%25/+/Stra%C3%9Fe", r.URL.EscapedPath())
		assert.Equal(t, "/a/b/%/+/Straße", r.URL.Path)
		assert.Equal(t, "q=a&q=b&x=+", r.URL.RawQuery)
		assert.Equal(t, "fixture.test", r.Host)
		assert.Equal(t, "explicit", r.Header.Get("x-default"))
		assert.Equal(t, "persist", r.Header.Get("x-other"))
		assert.Equal(t, "token", r.Header.Get("X-CSRF"))
		assert.Equal(t, "csrf=token", r.Header.Get("Cookie"))
		body, err := io.ReadAll(r.Body)
		if !assert.NoError(t, err) {
			return
		}
		mac := hmac.New(sha256.New, secret)
		_, err = mac.Write(body)
		assert.NoError(t, err)
		assert.Equal(t, hex.EncodeToString(mac.Sum(nil)), r.Header.Get("X-Signature"))
		r.Body = io.NopCloser(bytes.NewReader(body))
		reader, err := r.MultipartReader()
		if !assert.NoError(t, err) {
			return
		}
		field, err := reader.NextPart()
		if !assert.NoError(t, err) {
			return
		}
		fieldData, err := io.ReadAll(field)
		assert.NoError(t, err)
		assert.Equal(t, "field", field.FormName())
		assert.Equal(t, "value", string(fieldData))
		file, err := reader.NextPart()
		if !assert.NoError(t, err) {
			return
		}
		data, err := io.ReadAll(file)
		assert.NoError(t, err)
		assert.Equal(t, "report.txt", file.FileName())
		assert.Equal(t, "generated", string(data))
		assert.Equal(t, "text/plain", file.Header.Get("Content-Type"))
		w.Header().Set("Content-Type", "application/json")
		_, err = io.WriteString(w, "null")
		assert.NoError(t, err)
	}))
	t.Cleanup(server.Close)
	harness := &liveHarness{base: server.URL, client: nil, jar: NewCookieJar(), streams: nil, secret: secret}
	h := NewCallHandler[*liveHarness](WithDefaultHeaders(http.Header{"x-default": {"default"}, "x-other": {"persist"}}),
		WithMultipartGenerator("report", func(_ context.Context, args jsontext.Value) ([]byte, string, error) {
			assert.JSONEq(t, `{"report":true}`, string(args))
			return []byte("generated"), "text/plain", nil
		}), WithAuthScheme("hmac", func(_ context.Context, h *liveHarness, r *http.Request, b []byte) error {
			replay, err := r.GetBody()
			if err != nil {
				return err
			}
			defer func() { assert.NoError(t, replay.Close()) }()
			data, err := io.ReadAll(replay)
			if err != nil {
				return err
			}
			assert.Equal(t, b, data)
			mac := hmac.New(sha256.New, h.secret)
			if _, err = mac.Write(b); err != nil {
				return err
			}
			r.Header.Set("X-Signature", hex.EncodeToString(mac.Sum(nil)))
			return nil
		}))
	_, err := callFixture(t.Context(), h, harness, `{"method":"GET","path":"/seed"}`)
	require.NoError(t, err)
	// Act
	got, err := callFixture(t.Context(), h, harness, `{"method":"POST","path":"/{slash}/{pct}/{plus}/{unicode}",
 "path_params":{"slash":"a/b","pct":"%","plus":"+","unicode":"Straße"},"query":{"q":["a","b"],"x":" "},
 "host":"fixture.test","headers":{"X-DEFAULT":"explicit"},"use_cookies":true,"csrf":{"cookie":"csrf","header":"X-CSRF"},
 "auth":"hmac","multipart":{"fields":{"field":"value"},"files":[{"field":"file","filename":"report.txt","generator":"report","args":{"report":true}}]},"capture_media_type":true}`)
	// Assert
	require.NoError(t, err)
	assertResponse(t, map[string]any{"status": http.StatusOK, "body": nil, "media_type": "application/json"}, got)
	for _, fixture := range []string{
		`{"method":"GET","path":"/","host":"x","headers":{"hOsT":"y"}}`,
		`{"method":"GET","path":"/","csrf":{"cookie":"csrf","header":"X-Default"}}`,
		`{"method":"GET","path":"/{missing}"}`,
		`{"method":"GET","path":"/","path_params":{"unused":"x"}}`,
		`{"method":"GET","path":"/","query":{},"raw_query":""}`,
	} {
		_, err = callFixture(t.Context(), h, harness, fixture)
		require.Error(t, err, fixture)
	}
}

// TestLiveRepresentations exercises transport-exposed bytes, response normalization and strict records.
func TestLiveRepresentations(t *testing.T) {
	t.Parallel()
	// Arrange
	const entity = " body \n"
	var buffer bytes.Buffer
	compressor := gzip.NewWriter(&buffer)
	_, err := io.WriteString(compressor, entity)
	require.NoError(t, err)
	require.NoError(t, compressor.Close())
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		switch r.URL.Path {
		case "/identity":
			w.Header().Set("Content-Length", fmt.Sprint(len(entity)))
			_, _ = io.WriteString(w, entity)
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Length", fmt.Sprint(buffer.Len()))
			_, _ = w.Write(buffer.Bytes())
		case "/malformed":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = io.WriteString(w, "not gzip")
		case "/chunked":
			w.(http.Flusher).Flush()
			_, _ = io.WriteString(w, entity)
		case "/binary":
			_, _ = w.Write([]byte{0xff})
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = io.WriteString(w, strings.TrimPrefix(r.URL.Path, "/"))
		}
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	harness := &liveHarness{base: server.URL, client: server.Client(), jar: nil, streams: nil, secret: nil}
	h := NewCallHandler[*liveHarness]()
	// Act and assert
	for _, tc := range []struct {
		name, method, path, wire string
		body                     any
		length                   any
		encoding                 string
		fail                     bool
	}{
		{"identity", "GET", "/identity", `{}`, entity, true, "", false},
		{"gzip encoded", "GET", "/gzip", `{"disable_compression":true}`, entity, true, "gzip", false},
		{"gzip transparent", "GET", "/gzip", `{}`, entity, nil, "", false},
		{"http2 streamed", "GET", "/chunked", `{}`, entity, nil, "", false},
		{"head", "HEAD", "/identity", `{}`, nil, nil, "", false},
		{"empty", "GET", "/empty", `{}`, nil, true, "", false},
		{"invalid gzip", "GET", "/malformed", `{"disable_compression":true}`, nil, nil, "", true},
		{"invalid binary", "GET", "/binary", `{}`, nil, nil, "", true},
		{"ndjson", "GET", "/123%0Atrue%0A", "", []any{itestkit.JSONNumber("123"), true}, nil, "", false},
		{"ndjson adjacent", "GET", "/123%20true", "", nil, nil, "", true},
		{"ndjson blank line", "GET", "/123%0A%0Atrue", "", nil, nil, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := fmt.Sprintf(`{"method":%q,"path":%q`, tc.method, tc.path)
			if tc.wire != "" {
				fixture += `,"wire":` + tc.wire
			}
			fixture += "}"
			got, err := callFixture(t.Context(), h, harness, fixture)
			if tc.fail {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			if tc.body == nil {
				assert.NotContains(t, got, "body")
			} else {
				assert.Equal(t, tc.body, got["body"])
			}
			if tc.wire == "" {
				assert.NotContains(t, got, "wire")
				return
			}
			wire, ok := got["wire"].(map[string]any)
			require.True(t, ok)
			if tc.length == nil {
				assert.NotContains(t, wire, "content_length_matches")
			} else {
				assert.Equal(t, tc.length, wire["content_length_matches"])
			}
			assert.Equal(t, tc.encoding, wire["content_encoding"])
			assert.Equal(t, []any{}, wire["transfer_encoding"])
			decoded, _ := tc.body.(string)
			assert.Equal(t, fmt.Sprintf("%x", sha256.Sum256([]byte(decoded))), wire["decoded_sha256"])
		})
	}
	normalizer := NewMockBodyNormalizer(gomock.NewController(t))
	normalizer.EXPECT().NormalizeHTTPBody(gomock.Any()).Return("binary summary", true, nil)
	got, err := callFixture(t.Context(), NewCallHandler[*liveHarness](WithBodyNormalizer(normalizer)), harness, `{"method":"GET","path":"/binary","wire":{}}`)
	require.NoError(t, err)
	assert.Equal(t, "binary summary", got["body"])
	assert.Contains(t, got, "wire")
}
