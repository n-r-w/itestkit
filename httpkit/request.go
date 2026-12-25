// Package httpkit provides integration test handlers for HTTP and server-sent events.
package httpkit

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/n-r-w/itestkit/v2"
)

// QueryValues holds repeated HTTP query values; fixtures also accept scalar strings.
type QueryValues map[string][]string

// UnmarshalJSON accepts either a scalar string or an array of strings for each key.
func (q *QueryValues) UnmarshalJSON(raw []byte) error {
	var fields map[string]jsontext.Value
	if err := itestkit.DecodeStrictJSON(raw, &fields); err != nil {
		return err
	}
	if fields == nil {
		*q = nil
		return nil
	}
	values := make(QueryValues, len(fields))
	for name, value := range fields {
		switch value.Kind() {
		case jsontext.KindString:
			var scalar string
			if err := json.Unmarshal(value, &scalar); err != nil {
				return err
			}
			values[name] = []string{scalar}
		case jsontext.KindBeginArray:
			var entries []jsontext.Value
			if err := json.Unmarshal(value, &entries); err != nil {
				return err
			}
			list := make([]string, len(entries))
			for i, entry := range entries {
				if entry.Kind() != jsontext.KindString {
					return fmt.Errorf("query field %q requires string values", name)
				}
				if err := json.Unmarshal(entry, &list[i]); err != nil {
					return err
				}
			}
			values[name] = list
		case jsontext.KindInvalid, jsontext.KindNull, jsontext.KindFalse, jsontext.KindTrue, jsontext.KindNumber,
			jsontext.KindBeginObject, jsontext.KindEndObject, jsontext.KindEndArray:
			return fmt.Errorf("query field %q requires a string or array of strings", name)
		}
	}
	*q = values
	return nil
}

// Request describes an HTTP call and its requested observations.
type Request struct {
	// Method is the HTTP method.
	Method string `json:"method"`
	// Path is an absolute URL path template.
	Path string `json:"path"`
	// PathParams supplies unescaped segment values.
	PathParams map[string]string `json:"path_params"`
	// Query supplies structured query parameters.
	Query QueryValues `json:"query"`
	// RawQuery bypasses query encoding.
	RawQuery *string `json:"raw_query"`
	// Headers overrides default HTTP header values.
	Headers map[string]string `json:"headers"`
	// Host explicitly overrides the outgoing Host field.
	Host *string `json:"host"`
	// Body holds the original JSON entity bytes.
	Body jsontext.Value `json:"body"`
	// RawBody sends a literal text entity.
	RawBody *string `json:"raw_body"`
	// RawBodyBase64 sends an entity decoded from standard base64.
	RawBodyBase64 *string `json:"raw_body_base64"`
	// Multipart supplies form fields and uploads.
	Multipart *Multipart `json:"multipart"`
	// ResponseBody carries optional normalizer configuration.
	ResponseBody jsontext.Value `json:"response_body"`
	// UseCookies attaches cookies from the per-case jar.
	UseCookies bool `json:"use_cookies"`
	// CSRF derives a request header from a stored cookie.
	CSRF *CSRFConfig `json:"csrf"`
	// Auth names the signer used on the final request.
	Auth string `json:"auth"`
	// TimeoutMS bounds the request and response exchange.
	TimeoutMS int `json:"timeout_ms"`
	// CaptureHeaders selects response header names.
	CaptureHeaders []string `json:"capture_headers"`
	// CaptureCookies selects response cookie names.
	CaptureCookies []string `json:"capture_cookies"`
	// CaptureMediaType includes the response's parsed media type.
	CaptureMediaType bool `json:"capture_media_type"`
	// Wire enables transport metadata for a live call.
	Wire *WireConfig `json:"wire"`
}

// validate checks fixture inputs without consulting any harness or running generators.
func (r Request) validate() error {
	if err := r.validateRequestSources(); err != nil {
		return err
	}
	// Use a stand-in origin so leading slashes are interpreted as path data.
	base := new(url.URL)
	base.Scheme, base.Host = httpScheme, "fixture.invalid"
	if _, err := r.newHTTPRequest(context.Background(), base, nil); err != nil {
		return err
	}
	if err := validateTimeout(r.TimeoutMS); err != nil {
		return err
	}
	if err := r.validateHeaders(); err != nil {
		return err
	}
	if r.RawBodyBase64 != nil {
		_, err := decodeBodyBase64(*r.RawBodyBase64)
		return err
	}
	if r.Multipart != nil {
		return r.Multipart.validate()
	}
	return nil
}

// validateRequestSources rejects ambiguous fixture input before assembly.
func (r Request) validateRequestSources() error {
	if r.Query != nil && r.RawQuery != nil {
		return errors.New("query and raw_query are mutually exclusive")
	}
	if len(r.Body) > 0 && r.RawBody != nil {
		return errors.New("body and raw_body are mutually exclusive")
	}
	if r.RawBodyBase64 != nil && (len(r.Body) > 0 || r.RawBody != nil || r.Multipart != nil) ||
		r.Multipart != nil && (len(r.Body) > 0 || r.RawBody != nil) {
		return errors.New("body, raw_body, raw_body_base64 and multipart are mutually exclusive")
	}
	return nil
}

// buildURL expands path parameters while keeping decoded and escaped paths consistent.
func (r Request) buildURL(base *url.URL) (url.URL, error) {
	path := strings.TrimSpace(r.Path)
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "?") {
		return url.URL{}, fmt.Errorf("path must start with / and not contain a query: %q", r.Path)
	}
	escaped, err := expandPath(path, r.PathParams)
	if err != nil {
		return url.URL{}, err
	}
	decoded, err := url.PathUnescape(escaped)
	if err != nil {
		return url.URL{}, fmt.Errorf("decode expanded path: %w", err)
	}
	result := *base
	result.Path, result.RawPath = decoded, escaped
	result.Fragment, result.RawFragment = "", ""
	result.ForceQuery = false
	result.RawQuery = url.Values(r.Query).Encode()
	if r.RawQuery != nil {
		if strings.IndexFunc(*r.RawQuery, func(r rune) bool { return r < ' ' || r == '\x7f' }) >= 0 {
			return url.URL{}, errors.New("raw_query must not contain ASCII control characters")
		}
		result.RawQuery = *r.RawQuery
	}
	return result, nil
}

// expandPath encodes substituted values exactly once without reprocessing braces in data.
func expandPath(path string, params map[string]string) (string, error) {
	var out strings.Builder
	used := make(map[string]bool, len(params))
	for {
		literal, tail, hasParam := strings.Cut(path, "{")
		if strings.Contains(literal, "}") {
			return "", errors.New("unmatched } in HTTP path")
		}
		if err := writeLiteralPath(&out, literal); err != nil {
			return "", err
		}
		if !hasParam {
			break
		}
		name, rest, closed := strings.Cut(tail, "}")
		value, ok := params[name]
		if !closed || name == "" || strings.Contains(name, "{") || !ok {
			return "", fmt.Errorf("unresolved HTTP path placeholder %q", name)
		}
		used[name] = true
		out.WriteString(url.PathEscape(value))
		path = rest
	}
	if len(used) != len(params) {
		return "", errors.New("unused path_params in HTTP request")
	}
	return out.String(), nil
}

// writeLiteralPath preserves encoded delimiters even next to unescaped literal text.
func writeLiteralPath(out *strings.Builder, literal string) error {
	for i, segment := range strings.Split(literal, "/") {
		if i > 0 {
			out.WriteByte('/')
		}
		decoded, err := url.PathUnescape(segment)
		if err != nil {
			return fmt.Errorf("invalid escaped HTTP path: %w", err)
		}
		piece := new(url.URL)
		piece.Path, piece.RawPath = decoded, segment
		if piece.EscapedPath() != segment {
			// Escaping as a segment keeps an encoded slash from becoming a separator.
			segment = url.PathEscape(decoded)
		}
		out.WriteString(segment)
	}
	return nil
}

// newHTTPRequest uses the standard request parser for both fixture validation and assembly.
func (r Request) newHTTPRequest(ctx context.Context, base *url.URL, body []byte) (*http.Request, error) {
	endpoint, err := r.buildURL(base)
	if err != nil {
		return nil, err
	}
	method := strings.TrimSpace(r.Method)
	if method == "" {
		return nil, errors.New("method is required")
	}
	// A raw query can contain a literal '#'; parsing it as part of a URL would discard the suffix.
	rawQuery := endpoint.RawQuery
	endpoint.RawQuery = ""
	req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build HTTP request: %w", err)
	}
	req.URL.RawQuery = rawQuery
	return req, nil
}

// prepareRequest assembles a replayable request and applies harness-dependent options.
func (c config) prepareRequest(
	ctx context.Context, harness any, spec *Request, target transport, defaultAccept string,
) (*http.Request, *CookieJar, error) {
	body, contentType, err := c.buildBody(ctx, spec)
	if err != nil {
		return nil, nil, err
	}
	req, err := spec.newHTTPRequest(ctx, target.base, body)
	if err != nil {
		return nil, nil, err
	}
	c.applyHeaders(req, spec, contentType, defaultAccept)
	jar, err := applyRequestCookies(harness, target.client, req, spec)
	if err != nil {
		return nil, nil, err
	}
	if signErr := c.sign(ctx, harness, spec.Auth, req, body); signErr != nil {
		return nil, nil, signErr
	}
	return req, jar, nil
}

// buildBody returns final entity bytes and a generated content type when required.
func (c config) buildBody(ctx context.Context, r *Request) (body []byte, contentType string, err error) {
	switch {
	case r.RawBody != nil:
		return []byte(*r.RawBody), "", nil
	case r.RawBodyBase64 != nil:
		value, decodeErr := decodeBodyBase64(*r.RawBodyBase64)
		return value, "", decodeErr
	case r.Multipart != nil:
		return c.buildMultipart(ctx, r.Multipart)
	default:
		return r.Body, "", nil
	}
}

// decodeBodyBase64 checks and decodes the literal raw entity.
func decodeBodyBase64(raw string) ([]byte, error) {
	body, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("decode raw_body_base64: %w", err)
	}
	return body, nil
}

// validateHeaders rejects conflicting fixture-supplied headers before applying defaults.
func (r Request) validateHeaders() error {
	seen := make(map[string]bool, len(r.Headers))
	for name := range r.Headers {
		name = http.CanonicalHeaderKey(name)
		if seen[name] {
			return fmt.Errorf("duplicate case-insensitive HTTP header %q", name)
		}
		seen[name] = true
	}
	if seen["Host"] && r.Host != nil {
		return errors.New("host conflicts with explicit Host header")
	}
	if r.CSRF != nil {
		return r.CSRF.validate(seen)
	}
	return nil
}

// applyHeaders overlays decoded fixture values and handles Host separately from Header.
func (c config) applyHeaders(req *http.Request, r *Request, contentType, defaultAccept string) {
	for name, values := range c.headers {
		req.Header[name] = append([]string(nil), values...)
	}
	for name, value := range r.Headers {
		req.Header.Set(name, value)
	}
	if values := req.Header.Values("Host"); len(values) > 0 {
		req.Host = values[0]
	}
	req.Header.Del("Host")
	if r.Host != nil {
		req.Host = *r.Host
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if defaultAccept != "" && req.Header.Values("Accept") == nil {
		req.Header.Set("Accept", defaultAccept)
	}
}

// sign dispatches to an explicitly enabled signer after all request metadata is complete.
func (c config) sign(ctx context.Context, harness any, name string, req *http.Request, body []byte) error {
	if name == "" {
		return nil
	}
	signer := c.signers[name]
	if signer == nil {
		return fmt.Errorf("unknown HTTP auth scheme %q", name)
	}
	if err := signer(ctx, harness, req, body); err != nil {
		return fmt.Errorf("sign HTTP request with %q: %w", name, err)
	}
	return nil
}
