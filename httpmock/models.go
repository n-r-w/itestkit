package httpmock

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"unicode/utf8"
)

// QueryMode controls query parameter matching.
type QueryMode string

// HeadersMode controls HTTP header matching.
type HeadersMode string

// Ordering controls request order verification.
type Ordering string

// CountMode controls how expected_count is checked.
type CountMode string

const (
	// QueryModeExact requires exact parsed query equality.
	QueryModeExact QueryMode = "exact"
	// QueryModeSubset allows extra actual query parameters.
	QueryModeSubset QueryMode = "subset"
	// HeadersModeExact requires exact header equality.
	HeadersModeExact HeadersMode = "exact"
	// HeadersModeSubset allows extra actual headers.
	HeadersModeSubset HeadersMode = "subset"
	// OrderingStrict requires the observed request order to match the plan order.
	OrderingStrict Ordering = "strict"
	// OrderingAny ignores observed request order during verification.
	OrderingAny Ordering = "any"
	// CountModeExact requires exactly expected_count matching requests.
	CountModeExact CountMode = "exact"
	// CountModeAtLeast requires at least expected_count matching requests.
	CountModeAtLeast CountMode = "at_least"
)

// Plan describes planned HTTP calls for one test case.
type Plan struct {
	Calls    []CallExpectation `json:"calls"`
	Ordering Ordering          `json:"ordering,omitempty"`
}

// CallExpectation describes one expected HTTP request and its stub response.
type CallExpectation struct {
	Name           string              `json:"name,omitempty"`
	ExpectedCount  int                 `json:"expected_count"`
	CountMode      CountMode           `json:"count_mode,omitempty"`
	Method         string              `json:"method"`
	Path           string              `json:"path"`
	Query          map[string][]string `json:"query,omitempty"`
	QueryMode      QueryMode           `json:"query_mode,omitempty"`
	Headers        map[string][]string `json:"headers,omitempty"`
	HeadersMode    HeadersMode         `json:"headers_mode,omitempty"`
	HeadersPresent []string            `json:"headers_present,omitempty"`
	// Body matches an exact JSON value, including explicit null.
	Body jsontext.Value `json:"body,omitzero"`
	// BodySubset matches a structural subset of a JSON object.
	BodySubset jsontext.Value `json:"body_subset,omitzero"`
	// RawBody matches the literal body, including an explicitly empty string.
	RawBody        *string             `json:"raw_body,omitzero"`
	FormBody       map[string][]string `json:"form_body,omitempty"`
	FormBodySubset map[string][]string `json:"form_body_subset,omitempty"`
	Response       Response            `json:"response"`
}

// Response describes the HTTP response returned for a planned request.
type Response struct {
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers,omitempty"`
	// Body is the JSON document to return, including explicit null.
	Body jsontext.Value `json:"body,omitzero"`
	// RawBody is a literal response body instead of JSON.
	RawBody *string `json:"raw_body,omitzero"`
}

// ObservedRequest describes a request recorded by the mock server.
type ObservedRequest struct {
	// Method is the HTTP request method.
	Method string `json:"method"`
	// Path is the request URL path.
	Path string `json:"path"`
	// Query contains the decoded URL query parameters.
	Query map[string][]string `json:"query,omitempty"`
	// Headers contains the recorded HTTP headers.
	Headers map[string][]string `json:"headers,omitempty"`
	// Body retains the original byte sequence, which may not be valid UTF-8.
	Body string `json:"body,omitempty"`
	// BodyError describes a failed body capture; such requests cannot match an expectation.
	BodyError string `json:"body_error,omitzero"`
}

// MarshalJSONTo projects non-UTF-8 body bytes as base64 without changing the capture.
func (r ObservedRequest) MarshalJSONTo(enc *jsontext.Encoder) error {
	type observedFields ObservedRequest
	if utf8.ValidString(r.Body) {
		return json.MarshalEncode(enc, observedFields(r))
	}
	body := []byte(r.Body)
	r.Body = ""
	return json.MarshalEncode(enc, struct {
		// observedFields contains the request metadata without the binary body.
		observedFields `json:",inline"`
		// BodyBase64 carries the original bytes using the JSON byte-slice encoding.
		BodyBase64 []byte `json:"body_base64"`
	}{observedFields: observedFields(r), BodyBase64: body})
}

// cloneObservedRequests returns a deep copy of observed requests.
func cloneObservedRequests(requests []ObservedRequest) []ObservedRequest {
	cloned := make([]ObservedRequest, len(requests))
	for index, request := range requests {
		request.Query = cloneValues(request.Query)
		request.Headers = cloneValues(request.Headers)
		cloned[index] = request
	}
	return cloned
}

// CheckResult describes observed request matching state.
type CheckResult struct {
	MatchedCount       int               `json:"matched_count"`
	ObservedRequests   []ObservedRequest `json:"observed_requests"`
	LastMismatchReason string            `json:"last_mismatch_reason,omitempty"`
}

// PlanHTTPCallsResponse describes a successful plan step result.
type PlanHTTPCallsResponse struct {
	Planned       bool `json:"planned"`
	ExpectedCalls int  `json:"expected_calls"`
}
