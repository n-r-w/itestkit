package httpkit

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"
)

// handlerProvider supplies an in-process server.
type handlerProvider interface{ HTTPHandler() http.Handler }

// httpScheme is the transport scheme for unencrypted HTTP.
const httpScheme = "http"

// baseURLProvider supplies the current live server origin.
type baseURLProvider interface{ HTTPBaseURL() string }

// clientProvider optionally supplies a live HTTP client.
type clientProvider interface{ HTTPClient() *http.Client }

// transport is the per-operation execution target and any owned connection pool.
type transport struct {
	// base is the validated origin for request assembly.
	base    *url.URL
	handler http.Handler
	client  *http.Client
	// owned is set only when wire capture clones the caller's transport.
	owned *http.Transport
}

// selectTransportMode resolves automatic selection without accessing harness state.
func selectTransportMode(harness any, mode transportMode) (transportMode, error) {
	if mode != automatic {
		return mode, nil
	}
	_, hasLocal := harness.(handlerProvider)
	_, hasRemote := harness.(baseURLProvider)
	switch {
	case hasLocal && hasRemote:
		return automatic, errors.New("ambiguous HTTP transport: select WithInProcessTransport or WithLiveTransport")
	case hasLocal:
		return inProcess, nil
	case hasRemote:
		return live, nil
	default:
		return automatic, errors.New("HTTP harness requires HTTPHandler or HTTPBaseURL")
	}
}

// resolveTransport resolves current capabilities and checks wire support before request building.
func (c config) resolveTransport(harness any, mode transportMode, wire *WireConfig) (transport, error) {
	mode, err := selectTransportMode(harness, mode)
	if err != nil {
		return transport{}, err
	}
	local, hasLocal := harness.(handlerProvider)
	remote, hasRemote := harness.(baseURLProvider)
	if mode == live {
		if !hasRemote {
			return transport{}, errors.New("live transport requires HTTPBaseURL")
		}
		return resolveLiveTransport(harness, remote.HTTPBaseURL(), wire)
	}
	if !hasLocal {
		return transport{}, errors.New("in-process transport requires HTTPHandler")
	}
	if wire != nil {
		return transport{}, errors.New("wire capture requires live transport")
	}
	base, err := parseBaseURL(c.baseURL)
	if err != nil {
		return transport{}, err
	}
	handler := local.HTTPHandler()
	if handler == nil {
		return transport{}, errors.New("HTTPHandler returned nil")
	}
	return transport{base: base, handler: handler, client: nil, owned: nil}, nil
}

// resolveLiveTransport preserves caller policies and clones a transport only for wire capture.
func resolveLiveTransport(harness any, rawURL string, wire *WireConfig) (transport, error) {
	base, err := parseBaseURL(rawURL)
	if err != nil {
		return transport{}, err
	}
	var client *http.Client
	if provider, ok := harness.(clientProvider); ok {
		client = provider.HTTPClient()
	}
	if client == nil {
		client = &http.Client{
			Transport: nil, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Jar: nil, Timeout: 0,
		}
	}
	target := transport{base: base, handler: nil, client: client, owned: nil}
	if wire == nil {
		return target, nil
	}
	roundTripper := client.Transport
	if roundTripper == nil {
		roundTripper = http.DefaultTransport
	}
	original, ok := roundTripper.(*http.Transport)
	if !ok || original == nil {
		return transport{}, errors.New("wire capture requires a cloneable *http.Transport")
	}
	target.owned = original.Clone()
	if wire.DisableCompression {
		target.owned.DisableCompression = true
	}
	clone := *client
	clone.Transport = target.owned
	target.client = &clone
	return target, nil
}

// parseBaseURL rejects non-HTTP targets and missing hosts.
func parseBaseURL(raw string) (*url.URL, error) {
	base, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid HTTP base URL: %w", err)
	}
	if (base.Scheme != httpScheme && base.Scheme != "https") || base.Hostname() == "" {
		return nil, fmt.Errorf("HTTP base URL must include an HTTP(S) scheme and host: %q", raw)
	}
	return base, nil
}

// execute dispatches the same request through either transport.
func (target transport) execute(req *http.Request) (*http.Response, error) {
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	if target.handler != nil {
		// Incoming server requests expose RequestURI as well as a decoded URL.
		req.RequestURI = req.URL.RequestURI()
		recorder := httptest.NewRecorder()
		target.handler.ServeHTTP(recorder, req)
		return recorder.Result(), nil
	}
	//nolint:gosec // Test HTTP client intentionally sends requests to the harness-configured HTTPBaseURL.
	response, err := target.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute live HTTP request: %w", err)
	}
	return response, nil
}

// release closes idle connections only on the operation-owned transport.
func (target transport) release() {
	if target.owned != nil {
		target.owned.CloseIdleConnections()
	}
}

// validateTimeout rejects millisecond budgets that cannot represent a positive override.
func validateTimeout(ms int) error {
	if ms < 0 || int64(ms) > math.MaxInt64/int64(time.Millisecond) {
		return errors.New("timeout_ms is out of range")
	}
	return nil
}

// operationTimeout applies the fallback to a decoded budget without an override.
func operationTimeout(ms int, fallback time.Duration) time.Duration {
	if ms == 0 {
		return fallback
	}
	return time.Duration(ms) * time.Millisecond
}
