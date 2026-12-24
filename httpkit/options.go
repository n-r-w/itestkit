package httpkit

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Default origin and operation budget for fixtures without explicit overrides.
const (
	defaultBaseURL = "http://itestkit.local"
	defaultTimeout = 30 * time.Second
)

// transportMode identifies a selected transport or automatic capability resolution.
type transportMode uint8

// Supported transport selection modes.
const (
	automatic transportMode = iota
	inProcess
	live
)

// FileGenerator produces a multipart file and its media type.
type FileGenerator func(context.Context, jsontext.Value) ([]byte, string, error)

// RequestSigner signs a final request using the given case harness and read-only entity bytes.
type RequestSigner[C any] func(context.Context, C, *http.Request, []byte) error

// Option configures the HTTP presets.
type Option func(*config)

// config stores immutable preset options after assembly.
type config struct {
	// baseURL supplies the origin for in-process requests.
	baseURL string
	// mode selects the transport when automatic resolution is not desired.
	mode transportMode
	// headers supplies canonical default headers.
	headers http.Header
	// timeout bounds HTTP and SSE operations without a fixture override.
	timeout time.Duration
	// captureMediaType makes media type capture the default.
	captureMediaType bool
	bodyNormalizer   BodyNormalizer
	generators       map[string]FileGenerator
	signers          map[string]RequestSigner[any]
}

// newConfig applies preset options to a configuration shared by the handlers.
func newConfig(options []Option) config {
	c := config{baseURL: defaultBaseURL, mode: automatic, headers: nil, timeout: defaultTimeout, captureMediaType: false,
		bodyNormalizer: nil, generators: make(map[string]FileGenerator), signers: make(map[string]RequestSigner[any])}
	for _, option := range options {
		if option != nil {
			option(&c)
		}
	}
	return c
}

// WithBaseURL sets the in-process request origin.
func WithBaseURL(raw string) Option {
	return func(c *config) {
		if base := strings.TrimSpace(raw); base != "" {
			c.baseURL = base
		}
	}
}

// WithBodyNormalizer replaces default body normalization when handled.
func WithBodyNormalizer(normalizer BodyNormalizer) Option {
	return func(c *config) { c.bodyNormalizer = normalizer }
}

// WithInProcessTransport selects the in-process transport.
func WithInProcessTransport() Option { return func(c *config) { c.mode = inProcess } }

// WithLiveTransport selects the live transport.
func WithLiveTransport() Option { return func(c *config) { c.mode = live } }

// WithCaptureMediaType enables media type capture by default.
func WithCaptureMediaType() Option { return func(c *config) { c.captureMediaType = true } }

// WithDefaultHeaders supplies default request headers.
func WithDefaultHeaders(headers http.Header) Option {
	return func(c *config) {
		if c.headers == nil {
			c.headers = make(http.Header, len(headers))
		}
		// Group case variants before applying this options layer.
		canonical := make(http.Header, len(headers))
		for _, name := range slices.Sorted(maps.Keys(headers)) {
			folded := http.CanonicalHeaderKey(name)
			canonical[folded] = append(canonical[folded], headers[name]...)
		}
		maps.Copy(c.headers, canonical)
	}
}

// WithRequestTimeout sets the default request timeout; a non-positive value keeps the preset default.
func WithRequestTimeout(timeout time.Duration) Option {
	return func(c *config) {
		if timeout > 0 {
			c.timeout = timeout
		}
	}
}

// WithMultipartGenerator registers a multipart generator.
func WithMultipartGenerator(name string, generator FileGenerator) Option {
	return func(c *config) { c.generators[name] = generator }
}

// WithAuthScheme registers a typed request signer. The signer must accept the case harness type.
func WithAuthScheme[C any](name string, signer RequestSigner[C]) Option {
	return func(c *config) {
		if signer == nil {
			delete(c.signers, name)
			return
		}
		c.signers[name] = func(ctx context.Context, harness any, req *http.Request, body []byte) error {
			typed, ok := harness.(C)
			if harness != nil && !ok {
				return fmt.Errorf("auth scheme %q cannot sign for harness %T", name, harness)
			}
			return signer(ctx, typed, req, body)
		}
	}
}
