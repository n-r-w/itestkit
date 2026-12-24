package httpkit

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/n-r-w/itestkit/v2"
)

// Response is the fixture-visible result of an HTTP exchange.
type Response struct {
	// Status is the HTTP status code.
	Status int `json:"status"`
	// Headers contains selected headers; nil means capture was not requested.
	Headers map[string][]string `json:"headers,omitzero"`
	// Cookies contains selected cookies; nil means capture was not requested.
	Cookies map[string]Cookie `json:"cookies,omitzero"`
	// MediaType contains the MIME type without parameters when requested.
	MediaType *string `json:"media_type,omitzero"`
	// Body distinguishes absence from a decoded explicit null.
	Body *any `json:"body,omitzero"`
	// Wire contains only requested live transport observations.
	Wire *WireResponse `json:"wire,omitzero"`
}

// Cookie is the stable fixture view of a Set-Cookie value.
type Cookie struct {
	// Value is the cookie value.
	Value string `json:"value"`
	// Path is the cookie path attribute.
	Path string `json:"path"`
	// HTTPOnly is the HTTP-only attribute.
	HTTPOnly bool `json:"http_only"`
	// Secure is the secure attribute.
	Secure bool `json:"secure"`
	// SameSite is the fixture name of the cookie's same-site policy.
	SameSite string `json:"same_site"`
	// MaxAge is the optional cookie age in seconds.
	MaxAge int `json:"max_age,omitzero"`
}

// captureCookies projects only the selected cookies into the fixture view.
func captureCookies(cookies []*http.Cookie, names []string) map[string]Cookie {
	if names == nil {
		return nil
	}
	requested := make(map[string]bool, len(names))
	for _, name := range names {
		requested[strings.TrimSpace(name)] = true
	}
	result := make(map[string]Cookie, len(names))
	for _, cookie := range cookies {
		if !requested[cookie.Name] {
			continue
		}
		result[cookie.Name] = Cookie{Value: cookie.Value, Path: cookie.Path, HTTPOnly: cookie.HttpOnly,
			Secure: cookie.Secure, SameSite: sameSiteString(cookie.SameSite), MaxAge: cookie.MaxAge}
	}
	return result
}

// sameSiteDefault is the fixture name for unspecified same-site policy.
const sameSiteDefault = "Default"

// sameSiteString converts net/http policies into the fixture vocabulary.
func sameSiteString(policy http.SameSite) string {
	switch policy {
	case http.SameSiteDefaultMode:
		return sameSiteDefault
	case http.SameSiteLaxMode:
		return "Lax"
	case http.SameSiteStrictMode:
		return "Strict"
	case http.SameSiteNoneMode:
		return "None"
	default:
		return sameSiteDefault
	}
}

// WireConfig controls visibility of live transport metadata.
type WireConfig struct {
	// DisableCompression disables transparent transport compression handling.
	DisableCompression bool `json:"disable_compression"`
}

// WireResponse reports observable entity metadata, not on-the-wire HTTP frames.
type WireResponse struct {
	// ContentEncoding is the header exposed by net/http.
	ContentEncoding string `json:"content_encoding"`
	// TransferEncoding contains observed transfer codings in order.
	TransferEncoding []string `json:"transfer_encoding"`
	// ContentLengthMatches is present only for known lengths on non-HEAD responses.
	ContentLengthMatches *bool `json:"content_length_matches,omitzero"`
	// DecodedSHA256 is the hex digest of the decoded entity.
	DecodedSHA256 string `json:"decoded_sha256"`
}

// captureWire compares the declared length with encoded bytes and hashes decoded bytes.
func captureWire(resp *http.Response, method string, encoded, decoded []byte) *WireResponse {
	digest := sha256.Sum256(decoded)
	result := &WireResponse{
		ContentEncoding: resp.Header.Get("Content-Encoding"), TransferEncoding: append([]string{}, resp.TransferEncoding...),
		ContentLengthMatches: nil, DecodedSHA256: hex.EncodeToString(digest[:]),
	}
	if resp.ContentLength >= 0 && method != http.MethodHead {
		matches := resp.ContentLength == int64(len(encoded))
		result.ContentLengthMatches = &matches
	}
	return result
}

// captureResponse reads the entity before projecting its transport and application views.
func (c config) captureResponse(resp *http.Response, method string, spec *Request, jar *CookieJar) (*Response, error) {
	cookies := resp.Cookies()
	if jar != nil {
		jar.store(cookies)
	}
	encoded, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read HTTP response body: %w", err)
	}
	decoded, err := decodeEntity(resp, method, encoded)
	if err != nil {
		return nil, err
	}
	mediaType := responseMediaType(resp.Header)
	result := &Response{Status: resp.StatusCode, Headers: captureHeaders(resp.Header, spec.CaptureHeaders),
		Cookies: captureCookies(cookies, spec.CaptureCookies), MediaType: nil, Body: nil, Wire: nil}
	if spec.CaptureMediaType || c.captureMediaType {
		result.MediaType = &mediaType
	}
	if spec.Wire != nil {
		result.Wire = captureWire(resp, method, encoded, decoded)
	}
	result.Body, err = c.normalizeBody(resp, *spec, mediaType, decoded)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// closeResponseBody reports body close failures without replacing an earlier error.
func closeResponseBody(body io.Closer) error {
	if err := body.Close(); err != nil {
		return fmt.Errorf("close HTTP response body: %w", err)
	}
	return nil
}

// decodeEntity unwraps gzip only when net/http has not already decoded the entity.
func decodeEntity(resp *http.Response, method string, encoded []byte) ([]byte, error) {
	if method == http.MethodHead || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified {
		return nil, nil
	}
	if resp.Uncompressed || !strings.EqualFold(strings.TrimSpace(resp.Header.Get("Content-Encoding")), "gzip") {
		return encoded, nil
	}
	gzipReader, err := gzip.NewReader(bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("open gzip HTTP response: %w", err)
	}
	decoded, err := io.ReadAll(gzipReader)
	if err = errors.Join(err, gzipReader.Close()); err != nil {
		return nil, fmt.Errorf("decode gzip HTTP response: %w", err)
	}
	return decoded, nil
}

// responseMediaType removes parameters and canonicalizes the media type.
func responseMediaType(headers http.Header) string {
	media, _, _ := mime.ParseMediaType(headers.Get("Content-Type"))
	return media
}

// normalizeBody gives hooks an independent byte and header snapshot.
func (c config) normalizeBody(resp *http.Response, spec Request, mediaType string, decoded []byte) (*any, error) {
	if c.bodyNormalizer != nil {
		body, handled, err := c.bodyNormalizer.NormalizeHTTPBody(BodyNormalizationContext{Request: spec,
			Response: ResponseMeta{StatusCode: resp.StatusCode, Header: resp.Header.Clone()}, Body: bytes.Clone(decoded)})
		if err != nil {
			return nil, fmt.Errorf("normalize HTTP response body: %w", err)
		}
		if handled {
			return &body, nil
		}
	}
	return decodeBody(mediaType, decoded, spec.Wire != nil)
}

// decodeBody dispatches by the parsed content type and preserves JSON null.
func decodeBody(mediaType string, decoded []byte, wire bool) (*any, error) {
	if len(decoded) == 0 {
		return nil, nil //nolint:nilnil // No entity is distinct from JSON null.
	}
	var value any
	var err error
	switch {
	case mediaType == "application/json" || strings.HasSuffix(mediaType, "+json"):
		value, err = itestkit.DecodeExpectedJSON(decoded)
	case mediaType == "application/x-ndjson":
		value, err = decodeNDJSON(decoded)
	default:
		if !utf8.Valid(decoded) {
			return nil, errors.New("HTTP response body is not valid UTF-8; configure a BodyNormalizer for binary data")
		}
		if !wire {
			decoded = bytes.TrimSpace(decoded)
		}
		value = string(decoded)
	}
	if err != nil {
		return nil, fmt.Errorf("decode HTTP body (%s): %w", mediaType, err)
	}
	return &value, nil
}

// decodeNDJSON decodes one complete JSON value per LF-delimited record.
func decodeNDJSON(decoded []byte) ([]any, error) {
	records := make([]any, 0, bytes.Count(decoded, []byte{'\n'})+1)
	for line := range bytes.SplitSeq(bytes.TrimSuffix(decoded, []byte{'\n'}), []byte{'\n'}) {
		value, err := itestkit.DecodeExpectedJSON(line)
		if err != nil {
			return nil, fmt.Errorf("NDJSON record %d: %w", len(records)+1, err)
		}
		records = append(records, value)
	}
	return records, nil
}

// captureHeaders uses non-nil arrays for selected but absent response headers.
func captureHeaders(headers http.Header, names []string) map[string][]string {
	if names == nil {
		return nil
	}
	captured := make(map[string][]string, len(names))
	for _, name := range names {
		if name = strings.TrimSpace(name); name != "" {
			captured[name] = append([]string{}, headers.Values(name)...)
		}
	}
	return captured
}
