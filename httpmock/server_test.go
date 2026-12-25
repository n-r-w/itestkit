package httpmock

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/n-r-w/itestkit/v2"
)

// TestNewHandler checks planning, matching, and verification without a listener.
func TestNewHandler(t *testing.T) {
	t.Parallel()

	// Arrange.
	const path = "/charges"
	call := testCall(http.MethodPost, path, testResponse(http.StatusCreated))
	call.RawBody = stringPtr("ok")
	server := NewHandler(WithMaxRequestBodyBytes(2))
	require.NoError(t, server.Plan(t.Context(), testPlan(OrderingAny, call)))

	// Act.
	pending, pendingErr := server.Await(t.Context())
	matched := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewBufferString("ok"))
	server.ServeHTTP(matched, request)
	awaited, awaitErr := server.Await(t.Context())
	verified, verifyErr := server.Verify(t.Context())
	unexpected := httptest.NewRecorder()
	server.ServeHTTP(unexpected, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/unexpected", nil))
	_, unexpectedErr := server.Verify(t.Context())

	// Assert.
	assert.Empty(t, server.URL())
	require.Error(t, pendingErr)
	assert.Zero(t, pending.MatchedCount)
	assert.Equal(t, http.StatusCreated, matched.Code)
	require.NoError(t, awaitErr)
	assert.Equal(t, 1, awaited.MatchedCount)
	require.NoError(t, verifyErr)
	require.Len(t, verified.ObservedRequests, 1)
	assert.Equal(t, "ok", verified.ObservedRequests[0].Body)
	assert.Equal(t, http.StatusInternalServerError, unexpected.Code)
	require.Error(t, unexpectedErr)
}

// TestNewPassThroughHandler checks that only matching requests reach the wrapped handler with their body intact.
func TestNewPassThroughHandler(t *testing.T) {
	t.Parallel()

	// Arrange.
	const path = "/echo"
	calls := 0
	server := NewPassThroughHandler(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls++
		_, err := io.Copy(writer, request.Body)
		assert.NoError(t, err)
	}))
	call := testCall(http.MethodPost, path, testResponse(http.StatusCreated))
	call.RawBody = stringPtr("echo")
	require.NoError(t, server.Plan(t.Context(), testPlan(OrderingAny, call)))

	// Act.
	matched := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewBufferString("echo"))
	server.ServeHTTP(matched, request)
	_, verifyErr := server.Verify(t.Context())
	unexpected := httptest.NewRecorder()
	server.ServeHTTP(unexpected, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

	// Assert.
	assert.Empty(t, server.URL())
	assert.Equal(t, http.StatusOK, matched.Code)
	assert.Equal(t, "echo", matched.Body.String())
	require.NoError(t, verifyErr)
	assert.Equal(t, http.StatusInternalServerError, unexpected.Code)
	assert.Equal(t, 1, calls)
}

// TestServer_ReturnsPlannedResponse checks the main plan-record-verify flow through a real HTTP client.
func TestServer_ReturnsPlannedResponse(t *testing.T) {
	t.Parallel()

	call := testCall(http.MethodPost, "/charges", testResponse(http.StatusCreated))
	call.Name = "create-charge"
	call.Query = map[string][]string{"dry_run": {"false"}}
	call.QueryMode = QueryModeExact
	call.Headers = map[string][]string{"X-Request-ID": {"request-1"}}
	call.HeadersMode = HeadersModeSubset
	call.Body = rawJSON(t, `{"order_id":"order-1","amount":100}`)
	call.Response.Headers = map[string][]string{"Content-Type": {"application/json"}}
	call.Response.Body = rawJSON(t, `{"result":"approved"}`)

	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), testPlan(OrderingAny, call)))

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL()+"/charges?dry_run=false",
		bytes.NewBufferString(`{"amount":100,"order_id":"order-1"}`),
	)
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Request-ID", "request-1")

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, response.Body.Close())
	})
	responseBody, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusCreated, response.StatusCode)
	assert.JSONEq(t, `{"result":"approved"}`, string(responseBody))

	result, err := server.Verify(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, result.MatchedCount)
	require.Len(t, result.ObservedRequests, 1)
	assert.Equal(t, http.MethodPost, result.ObservedRequests[0].Method)
	assert.Equal(t, "/charges", result.ObservedRequests[0].Path)
}

// TestServer_JSONBodyNumbers checks exact and subset bodies without numeric coercion.
func TestServer_JSONBodyNumbers(t *testing.T) {
	t.Parallel()

	for _, field := range []string{"body", "body_subset"} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			for _, scenario := range []struct {
				name   string
				body   string
				status int
			}{
				{name: "same lexemes", body: `{"id":9007199254740993,"rate":1}`, status: http.StatusNoContent},
				{name: "adjacent integer", body: `{"id":9007199254740992,"rate":1}`, status: http.StatusInternalServerError},
				{name: "different lexeme", body: `{"id":9007199254740993,"rate":1.0}`, status: http.StatusInternalServerError},
				{name: "trailing garbage", body: `{"id":9007199254740993,"rate":1}x`, status: http.StatusInternalServerError},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					t.Parallel()

					// Arrange.
					plan := decodePlan(t, `{"calls":[{"method":"POST","path":"/orders","expected_count":1,`+
						`"`+field+`":{"id":9007199254740993,"rate":1},"response":{"status":204}}]}`)
					server := NewHandler()
					require.NoError(t, server.Plan(t.Context(), plan))
					recorder := httptest.NewRecorder()

					// Act.
					server.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/orders",
						bytes.NewBufferString(scenario.body)))
					_, err := server.Verify(t.Context())

					// Assert.
					assert.Equal(t, scenario.status, recorder.Code)
					if scenario.status == http.StatusNoContent {
						require.NoError(t, err)
					} else {
						require.Error(t, err)
					}
				})
			}
		})
	}
}

// TestServer_VerifyReportsMismatch checks that request mismatches fail final verification.
func TestServer_VerifyReportsMismatch(t *testing.T) {
	t.Parallel()

	call := testCall(http.MethodPost, "/charges", testResponse(http.StatusOK))
	call.BodySubset = rawJSON(t, `{"order_id":"order-1"}`)

	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), testPlan("", call)))

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL()+"/charges",
		bytes.NewBufferString(`{"order_id":"order-2"}`),
	)
	require.NoError(t, err)

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, response.Body.Close())
	})

	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)
	result, verifyErr := server.Verify(t.Context())
	require.Error(t, verifyErr)
	assert.Equal(t, 0, result.MatchedCount)
	assert.Contains(t, verifyErr.Error(), "method mismatch")
}

// TestServer_HeadersPresentAcceptsDynamicValues checks required headers without comparing generated values.
func TestServer_HeadersPresentAcceptsDynamicValues(t *testing.T) {
	t.Parallel()

	// ARRANGE: the plan checks one fixed header value and two dynamic headers by presence only.
	plan := decodePlan(t, `{
		"calls": [
			{
				"expected_count": 1,
				"method": "POST",
				"path": "/charges",
				"headers_mode": "subset",
				"headers": {"X-Service-ID": ["admin"]},
				"headers_present": ["X-Timestamp", "X-Signature"],
				"response": {"status": 204}
			}
		]
	}`)
	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), plan))

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL()+"/charges", http.NoBody)
	require.NoError(t, err)
	request.Header.Set("X-Service-ID", "admin")
	request.Header.Set("x-timestamp", "2026-06-28T12:00:00Z")
	request.Header.Set("X-Signature", "generated-signature")

	// ACT: the request matches because required dynamic headers are present.
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, response.Body.Close())
	})
	result, verifyErr := server.Verify(t.Context())

	// ASSERT: value matching and presence-only matching work together.
	assert.Equal(t, http.StatusNoContent, response.StatusCode)
	require.NoError(t, verifyErr)
	assert.Equal(t, 1, result.MatchedCount)
}

// TestServer_HeadersPresentReportsMissingHeader checks that presence-only headers are still required.
func TestServer_HeadersPresentReportsMissingHeader(t *testing.T) {
	t.Parallel()

	// ARRANGE: the plan requires two dynamic headers but the request will send only one of them.
	plan := decodePlan(t, `{
		"calls": [
			{
				"expected_count": 1,
				"method": "POST",
				"path": "/charges",
				"headers_present": ["X-Timestamp", "X-Signature"],
				"response": {"status": 204}
			}
		]
	}`)
	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), plan))

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL()+"/charges", http.NoBody)
	require.NoError(t, err)
	request.Header.Set("X-Timestamp", "2026-06-28T12:00:00Z")

	// ACT: the server records the request, but matcher rejects the missing required header.
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, response.Body.Close())
	})
	result, verifyErr := server.Verify(t.Context())

	// ASSERT: the mismatch names the absent header so fixture failures are actionable.
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)
	require.Error(t, verifyErr)
	assert.Equal(t, 0, result.MatchedCount)
	assert.Contains(t, verifyErr.Error(), "headers_present mismatch")
	assert.Contains(t, verifyErr.Error(), "X-Signature")
}

// TestServer_PassThroughDelegatesToWrappedHandler checks that the recorder keeps the request body available for the wrapped handler.
func TestServer_PassThroughDelegatesToWrappedHandler(t *testing.T) {
	t.Parallel()

	call := testCall(http.MethodPost, "/charges", testResponse(http.StatusOK))
	call.BodySubset = rawJSON(t, `{"order_id":"order-1"}`)

	server := NewPassThroughServer(t, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			return
		}
		assert.JSONEq(t, `{"order_id":"order-1","amount":100}`, string(body))
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusAccepted)
		_, _ = writer.Write([]byte(`{"from":"wrapped"}`))
	}))
	require.NoError(t, server.Plan(t.Context(), testPlan("", call)))

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL()+"/charges",
		bytes.NewBufferString(`{"order_id":"order-1","amount":100}`),
	)
	require.NoError(t, err)

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, response.Body.Close())
	})
	responseBody, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusAccepted, response.StatusCode)
	assert.JSONEq(t, `{"from":"wrapped"}`, string(responseBody))
	result, err := server.Verify(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, result.MatchedCount)
}

// TestServer_FormBodySubset checks order-insensitive matching for form-encoded request bodies.
func TestServer_FormBodySubset(t *testing.T) {
	t.Parallel()

	call := testCall(http.MethodPost, "/pay", testResponse(http.StatusOK))
	call.FormBodySubset = map[string][]string{"OPERATION": {"Init"}, "AMOUNT": {"1000"}}
	call.Response.RawBody = stringPtr("RESULT=0")

	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), testPlan("", call)))

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL()+"/pay",
		bytes.NewBufferString("AMOUNT=1000&EXTRA=1&OPERATION=Init"),
	)
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, response.Body.Close())
	})

	assert.Equal(t, http.StatusOK, response.StatusCode)
	result, err := server.Verify(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, result.MatchedCount)
}

// TestServer_RawBodyAndQuerySubset checks raw body matching and order-insensitive query subset matching.
func TestServer_RawBodyAndQuerySubset(t *testing.T) {
	t.Parallel()

	call := testCall(http.MethodPost, "/raw", testResponse(http.StatusAccepted))
	call.Query = map[string][]string{"tag": {"b", "a"}}
	call.QueryMode = QueryModeSubset
	call.RawBody = stringPtr("plain body")
	call.Response.RawBody = stringPtr("accepted")

	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), testPlan("", call)))

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		server.URL()+"/raw?extra=1&tag=a&tag=b",
		bytes.NewBufferString("plain body"),
	)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, response.Body.Close())
	})
	responseBody, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusAccepted, response.StatusCode)
	assert.Equal(t, "accepted", string(responseBody))
	_, verifyErr := server.Verify(t.Context())
	require.NoError(t, verifyErr)
}

// TestServer_CountModeAtLeastAllowsExtraMatchingRequests checks polling-style request verification.
func TestServer_CountModeAtLeastAllowsExtraMatchingRequests(t *testing.T) {
	t.Parallel()

	call := testCall(http.MethodGet, "/status", testResponse(http.StatusOK))
	call.ExpectedCount = 1
	call.CountMode = CountModeAtLeast

	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), testPlan("", call)))

	getURL(t, server.URL()+"/status")
	getURL(t, server.URL()+"/status")

	result, verifyErr := server.Verify(t.Context())
	require.NoError(t, verifyErr)
	assert.Equal(t, 2, result.MatchedCount)
}

// TestServer_ExpectedCountZeroRejectsMatchingRequest checks that zero-count expectations reject matching calls.
func TestServer_ExpectedCountZeroRejectsMatchingRequest(t *testing.T) {
	t.Parallel()

	call := testCall(http.MethodGet, "/forbidden", testResponse(http.StatusOK))
	call.ExpectedCount = 0

	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), testPlan("", call)))

	responseBody, statusCode := getURLBody(t, server.URL()+"/forbidden")

	assert.Equal(t, http.StatusInternalServerError, statusCode)
	assert.Equal(t, unexpectedRequestBody, responseBody)
	_, verifyErr := server.Verify(t.Context())
	require.Error(t, verifyErr)
	assert.Contains(t, verifyErr.Error(), "unexpected request")
}

// TestServer_EmptyStrictPlanRejectsUnexpectedRequest verifies zero-call plans report mismatches without panicking.
func TestServer_EmptyStrictPlanRejectsUnexpectedRequest(t *testing.T) {
	t.Parallel()

	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), testPlan(OrderingStrict)))

	responseBody, statusCode := getURLBody(t, server.URL()+"/unexpected")

	assert.Equal(t, http.StatusInternalServerError, statusCode)
	assert.Equal(t, unexpectedRequestBody, responseBody)
	_, verifyErr := server.Verify(t.Context())
	require.Error(t, verifyErr)
	assert.Contains(t, verifyErr.Error(), "unexpected request")
}

// TestServer_AwaitEvaluatesCanceledContext checks runner-compatible final await evaluation.
func TestServer_AwaitEvaluatesCanceledContext(t *testing.T) {
	t.Parallel()

	server := NewServer(t)
	require.NoError(t, server.Plan(t.Context(), testPlan("", testCall(http.MethodGet, "/ready", testResponse(http.StatusOK)))))
	getURL(t, server.URL()+"/ready")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	result, awaitErr := server.Await(ctx)

	require.NoError(t, awaitErr)
	assert.Equal(t, 1, result.MatchedCount)
}

// TestServer_Ordering checks strict and any-order verification rules.
func TestServer_Ordering(t *testing.T) {
	t.Parallel()

	t.Run("strict fails on reversed calls", func(t *testing.T) {
		t.Parallel()

		server := NewServer(t)
		require.NoError(t, server.Plan(t.Context(), twoCallPlan(OrderingStrict)))

		getURL(t, server.URL()+"/second")
		getURL(t, server.URL()+"/first")

		_, verifyErr := server.Verify(t.Context())
		require.Error(t, verifyErr)
		assert.Contains(t, verifyErr.Error(), "strict ordering mismatch")
	})

	t.Run("any passes on reversed calls", func(t *testing.T) {
		t.Parallel()

		server := NewServer(t)
		require.NoError(t, server.Plan(t.Context(), twoCallPlan(OrderingAny)))

		getURL(t, server.URL()+"/second")
		getURL(t, server.URL()+"/first")

		result, verifyErr := server.Verify(t.Context())
		require.NoError(t, verifyErr)
		assert.Equal(t, 2, result.MatchedCount)
	})
}

// TestServer_RecordsBodyCaptureFailures checks that unreadable requests are recorded but never match a plan.
func TestServer_RecordsBodyCaptureFailures(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		plan       string
		body       io.Reader
		wantStatus int
		wantError  string
	}{
		{
			name:       "oversized with zero calls",
			plan:       `{"calls":[]}`,
			body:       bytes.NewBufferString("too large"),
			wantStatus: http.StatusRequestEntityTooLarge,
			wantError:  "request body exceeds limit",
		},
		{
			name:       "oversized without body predicate",
			plan:       `{"ordering":"strict","calls":[{"method":"POST","path":"/upload","expected_count":1,"response":{"status":200}}]}`,
			body:       bytes.NewBufferString("too large"),
			wantStatus: http.StatusRequestEntityTooLarge,
			wantError:  "request body exceeds limit",
		},
		{
			name:       "body read error",
			plan:       `{"calls":[{"method":"POST","path":"/upload","expected_count":1,"response":{"status":200}}]}`,
			body:       iotest.ErrReader(io.ErrUnexpectedEOF),
			wantStatus: http.StatusBadRequest,
			wantError:  "read request body: unexpected EOF",
		},
		{
			name:       "oversized read paired with error",
			plan:       `{"calls":[]}`,
			body:       &dataAndErrorReader{data: []byte("12345"), err: io.ErrUnexpectedEOF, done: false},
			wantStatus: http.StatusRequestEntityTooLarge,
			wantError:  "request body exceeds limit",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Arrange.
			server := NewHandler(WithMaxRequestBodyBytes(4))
			require.NoError(t, server.Plan(t.Context(), decodePlan(t, tc.plan)))
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/upload?id=7", tc.body)
			request.Header.Set("X-Trace", "upload-7")
			response := httptest.NewRecorder()

			// Act.
			server.ServeHTTP(response, request)
			verified, verifyErr := server.Verify(t.Context())
			_, awaitErr := server.Await(t.Context())

			// Assert.
			assert.Equal(t, tc.wantStatus, response.Code)
			if tc.wantStatus == http.StatusBadRequest {
				assert.Contains(t, response.Body.String(), "read request body")
			}
			require.ErrorContains(t, verifyErr, tc.wantError)
			require.ErrorContains(t, awaitErr, tc.wantError)
			assert.Zero(t, verified.MatchedCount)
			assert.Contains(t, verified.LastMismatchReason, tc.wantError)
			require.Len(t, verified.ObservedRequests, 1)
			observed := verified.ObservedRequests[0]
			assert.Equal(t, http.MethodPost, observed.Method)
			assert.Equal(t, "/upload", observed.Path)
			assert.Equal(t, map[string][]string{"id": {"7"}}, observed.Query)
			assert.Equal(t, map[string][]string{"X-Trace": {"upload-7"}}, observed.Headers)
			assert.Contains(t, observed.BodyError, tc.wantError)
		})
	}
}

// TestServer_RecordsOversizedRequestBeforeBodyClose ensures slow body close cannot hide a violation.
func TestServer_RecordsOversizedRequestBeforeBodyClose(t *testing.T) {
	t.Parallel()

	// Arrange.
	server := NewHandler(WithMaxRequestBodyBytes(4))
	require.NoError(t, server.Plan(t.Context(), decodePlan(t, `{"calls":[]}`)))
	closing := make(chan struct{})
	release := make(chan struct{})
	body := &blockingCloseReadCloser{
		reader:  bytes.NewBufferString("12345"),
		closing: closing,
		release: release,
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/upload", nil)
	request.Body = body
	response := httptest.NewRecorder()
	done := make(chan struct{})

	// Act.
	go func() {
		defer close(done)
		server.ServeHTTP(response, request)
	}()
	<-closing
	verified, verifyErr := server.Verify(t.Context())
	close(release)
	<-done

	// Assert.
	assert.Equal(t, http.StatusRequestEntityTooLarge, response.Code)
	assert.Equal(t, "close", response.Header().Get("Connection"))
	require.ErrorContains(t, verifyErr, "request body exceeds limit")
	require.Len(t, verified.ObservedRequests, 1)
	assert.Equal(t, "request body exceeds limit", verified.ObservedRequests[0].BodyError)
}

// TestServer_MaxInt64BodyLimitDoesNotOverflow checks that math.MaxInt64 captures bodies without overflow.
func TestServer_MaxInt64BodyLimitDoesNotOverflow(t *testing.T) {
	t.Parallel()

	// Arrange.
	server := NewHandler(WithMaxRequestBodyBytes(math.MaxInt64))
	require.NoError(t, server.Plan(t.Context(), decodePlan(t,
		`{"calls":[{"method":"POST","path":"/upload","raw_body":"abc","expected_count":1,"response":{"status":200}}]}`)))
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/upload", bytes.NewBufferString("abc"))
	response := httptest.NewRecorder()

	// Act.
	server.ServeHTTP(response, request)
	verified, verifyErr := server.Verify(t.Context())

	// Assert.
	assert.Equal(t, http.StatusOK, response.Code)
	require.NoError(t, verifyErr)
	require.Len(t, verified.ObservedRequests, 1)
	assert.Equal(t, "abc", verified.ObservedRequests[0].Body)
}

// dataAndErrorReader returns its payload and error in a single Read call.
type dataAndErrorReader struct {
	// data holds the bytes returned on the first Read.
	data []byte
	// err is the terminal error returned alongside data.
	err error
	// done tracks whether the first Read already occurred.
	done bool
}

var _ io.Reader = (*dataAndErrorReader)(nil)

func (r *dataAndErrorReader) Read(dst []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	r.done = true
	n := copy(dst, r.data)
	return n, r.err
}

// blockingCloseReadCloser signals when Close starts and blocks until release is closed.
type blockingCloseReadCloser struct {
	// reader provides body bytes for Read calls.
	reader io.Reader
	// closing is closed once Close begins executing.
	closing chan struct{}
	// release unblocks Close when closed by the test.
	release chan struct{}
}

var (
	_ io.Reader     = (*blockingCloseReadCloser)(nil)
	_ io.ReadCloser = (*blockingCloseReadCloser)(nil)
)

func (r *blockingCloseReadCloser) Read(dst []byte) (int, error) {
	return r.reader.Read(dst)
}

func (r *blockingCloseReadCloser) Close() error {
	close(r.closing)
	<-r.release
	return nil
}

// TestNewRegistry_IncludesPresetAndCustom checks registry composition.
func TestNewRegistry_IncludesPresetAndCustom(t *testing.T) {
	t.Parallel()

	// Arrange.
	custom := map[string]itestkit.Handler[testHarness]{"CustomAction": stubHandler[testHarness]{}}

	// Act.
	registry, err := NewRegistry(custom)
	_, presetCollision := NewRegistry(map[string]itestkit.Handler[testHarness]{
		PlanHTTPCallsHandlerName: stubHandler[testHarness]{},
	})
	_, customCollision := NewRegistry(custom, custom)

	// Assert.
	require.NoError(t, err)
	require.Error(t, presetCollision)
	require.Error(t, customCollision)
	assert.ElementsMatch(t, []string{
		PlanHTTPCallsHandlerName,
		AwaitHTTPCallsHandlerName,
		VerifyHTTPCallsHandlerName,
		"CustomAction",
	}, registry.Supported())
}

// TestServer_RequiresPlan checks that a successful empty plan is distinct from a fresh server.
func TestServer_RequiresPlan(t *testing.T) {
	t.Parallel()

	// Arrange.
	server := NewHandler()

	// Act.
	_, awaitBeforePlan := server.Await(t.Context())
	_, verifyBeforePlan := server.Verify(t.Context())
	require.NoError(t, server.Plan(t.Context(), testPlan(OrderingAny)))
	awaited, awaitErr := server.Await(t.Context())
	verified, verifyErr := server.Verify(t.Context())

	// Assert.
	require.Error(t, awaitBeforePlan)
	require.Error(t, verifyBeforePlan)
	require.NoError(t, awaitErr)
	require.NoError(t, verifyErr)
	assert.Empty(t, awaited.ObservedRequests)
	assert.Empty(t, verified.ObservedRequests)
}

// TestNewRegistry_Targets checks that named-only harnesses route all three steps independently.
func TestNewRegistry_Targets(t *testing.T) {
	t.Parallel()

	// Arrange.
	harness := namedHarness{servers: map[string]*Server{"A": NewHandler(), "B": NewHandler()}}
	registry, err := NewRegistry[namedHarness]()
	require.NoError(t, err)

	// Act.
	planErr := invokeFixture(t, registry, harness, PlanHTTPCallsHandlerName, `{"target":"A","calls":[]}`)
	awaitA := invokeFixture(t, registry, harness, AwaitHTTPCallsHandlerName, `{"target":"A"}`)
	verifyA := invokeFixture(t, registry, harness, VerifyHTTPCallsHandlerName, `{"target":"A"}`)
	awaitB := invokeFixture(t, registry, harness, AwaitHTTPCallsHandlerName, `{"target":"B"}`)
	verifyB := invokeFixture(t, registry, harness, VerifyHTTPCallsHandlerName, `{"target":"B"}`)
	unknown := invokeFixture(t, registry, harness, VerifyHTTPCallsHandlerName, `{"target":"unknown"}`)
	missingDefault := invokeFixture(t, registry, harness, VerifyHTTPCallsHandlerName, `{}`)

	// Assert.
	require.NoError(t, planErr)
	require.NoError(t, awaitA)
	require.NoError(t, verifyA)
	require.ErrorContains(t, awaitB, "unplanned")
	require.ErrorContains(t, verifyB, "unplanned")
	require.ErrorIs(t, unknown, errUnknownHTTPMock)
	require.Error(t, missingDefault)
}

// TestNewRegistry_DefaultTarget checks dispatch with a default-only harness.
func TestNewRegistry_DefaultTarget(t *testing.T) {
	t.Parallel()

	// Arrange.
	harness := testHarness{server: NewHandler()}
	registry, err := NewRegistry[testHarness]()
	require.NoError(t, err)

	// Act.
	planErr := invokeFixture(t, registry, harness, PlanHTTPCallsHandlerName, `{"calls":[]}`)
	awaitErr := invokeFixture(t, registry, harness, AwaitHTTPCallsHandlerName, `{}`)
	verifyErr := invokeFixture(t, registry, harness, VerifyHTTPCallsHandlerName, `{"target":""}`)
	unexpectedTarget := invokeFixture(t, registry, harness, VerifyHTTPCallsHandlerName, `{"target":"A"}`)

	// Assert.
	require.NoError(t, planErr)
	require.NoError(t, awaitErr)
	require.NoError(t, verifyErr)
	require.Error(t, unexpectedTarget)
}

// TestNewRegistry_InvalidEnvelopes rejects malformed fixture requests without replacing an active plan.
func TestNewRegistry_InvalidEnvelopes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, handler, raw string }{
		{name: "missing calls", handler: PlanHTTPCallsHandlerName, raw: `{}`},
		{name: "null calls", handler: PlanHTTPCallsHandlerName, raw: `{"calls":null}`},
		{name: "null plan", handler: PlanHTTPCallsHandlerName, raw: `null`},
		{name: "null plan target", handler: PlanHTTPCallsHandlerName, raw: `{"target":null,"calls":[]}`},
		{name: "numeric plan target", handler: PlanHTTPCallsHandlerName, raw: `{"target":1,"calls":[]}`},
		{name: "null await target", handler: AwaitHTTPCallsHandlerName, raw: `{"target":null}`},
		{name: "null verify target", handler: VerifyHTTPCallsHandlerName, raw: `{"target":null}`},
		{name: "object verify target", handler: VerifyHTTPCallsHandlerName, raw: `{"target":{}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			harness := testHarness{server: NewHandler()}
			registry, err := NewRegistry[testHarness]()
			require.NoError(t, err)
			const plan = `{"target":"","calls":[{"method":"GET","path":"/kept","expected_count":1,"response":{"status":200}}]}`
			require.NoError(t, invokeFixture(t, registry, harness, PlanHTTPCallsHandlerName, plan))
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/kept", http.NoBody)
			response := httptest.NewRecorder()
			harness.server.ServeHTTP(response, request)
			require.Equal(t, http.StatusOK, response.Code)
			handler, err := registry.Resolve(tc.handler)
			require.NoError(t, err)

			// Act
			_, decodeErr := handler.DecodeRequest(rawJSON(t, tc.raw))
			verifyErr := invokeFixture(t, registry, harness, VerifyHTTPCallsHandlerName, `{}`)
			result, stateErr := harness.server.Verify(t.Context())

			// Assert
			require.Error(t, decodeErr)
			require.NoError(t, verifyErr)
			require.NoError(t, stateErr)
			require.Equal(t, 1, result.MatchedCount)
			require.Len(t, result.ObservedRequests, 1)
			require.Equal(t, "/kept", result.ObservedRequests[0].Path)
		})
	}
}

// TestVerifyHTTPCalls_BinaryCapture verifies lossless forwarding and JSON-safe capture of binary and text bodies.
func TestVerifyHTTPCalls_BinaryCapture(t *testing.T) {
	t.Parallel()
	// Arrange
	server := NewPassThroughHandler(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.Copy(writer, request.Body)
	}))
	harness := testHarness{server: server}
	registry, err := NewRegistry[testHarness]()
	require.NoError(t, err)
	const plan = `{"calls":[
		{"method":"POST","path":"/binary","expected_count":1,"response":{"status":200}},
		{"method":"POST","path":"/text","expected_count":1,"raw_body":"café","response":{"status":200}}
	]}`
	require.NoError(t, invokeFixture(t, registry, harness, PlanHTTPCallsHandlerName, plan))
	verify, err := registry.Resolve(VerifyHTTPCallsHandlerName)
	require.NoError(t, err)
	request, err := verify.DecodeRequest(rawJSON(t, `{}`))
	require.NoError(t, err)

	binary, text := []byte{0xff}, []byte("café")
	binaryRequest := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/binary", bytes.NewReader(binary))
	textRequest := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/text", bytes.NewReader(text))
	binaryResponse, textResponse := httptest.NewRecorder(), httptest.NewRecorder()

	// Act
	server.ServeHTTP(binaryResponse, binaryRequest)
	server.ServeHTTP(textResponse, textRequest)
	result, invokeErr := verify.Invoke(t.Context(), harness, request)
	projected, normalizeErr := verify.NormalizeResponse(result)

	// Assert
	require.Equal(t, http.StatusOK, binaryResponse.Code)
	require.Equal(t, binary, binaryResponse.Body.Bytes())
	require.Equal(t, http.StatusOK, textResponse.Code)
	require.Equal(t, text, textResponse.Body.Bytes())
	require.NoError(t, invokeErr)
	require.NoError(t, normalizeErr)
	want, err := verify.DecodeExpectedResponse(rawJSON(t, `{"matched_count":2,"observed_requests":[
		{"method":"POST","path":"/binary","body_base64":"/w=="},
		{"method":"POST","path":"/text","body":"café"}
	]}`))
	require.NoError(t, err)
	require.NoError(t, itestkit.MatchExpectedJSON(want, projected, itestkit.MatchModeExact))
}

// invokeFixture resolves and executes a fixture step through the preset registry.
func invokeFixture[C any](t *testing.T, registry itestkit.HandlerRegistry[C], h C, name, raw string) error {
	t.Helper()
	handler, err := registry.Resolve(name)
	require.NoError(t, err)
	request, err := handler.DecodeRequest(rawJSON(t, raw))
	if err != nil {
		return err
	}
	_, err = handler.Invoke(t.Context(), h, request)
	return err
}

// errUnknownHTTPMock is the harness lookup error that dispatch must preserve.
var errUnknownHTTPMock = errors.New("unknown mock server")

// namedHarness supplies mock servers without a default.
type namedHarness struct {
	servers map[string]*Server
}

// HTTPMockByName looks up a configured server.
func (h namedHarness) HTTPMockByName(name string) (*Server, error) {
	if server, ok := h.servers[name]; ok {
		return server, nil
	}
	return nil, errUnknownHTTPMock
}

// testHarness supplies a default mock server.
type testHarness struct {
	server *Server
}

// HTTPMock returns the per-case HTTP mock server.
func (harness testHarness) HTTPMock() *Server {
	return harness.server
}

type stubHandler[C any] struct{}

var _ itestkit.Handler[testHarness] = stubHandler[testHarness]{}

// DecodeRequest returns an empty request for the registry composition test.
func (stubHandler[C]) DecodeRequest(_ jsontext.Value) (any, error) {
	return struct{}{}, nil
}

// DecodeExpectedResponse returns an empty response for the registry composition test.
func (stubHandler[C]) DecodeExpectedResponse(_ jsontext.Value) (any, error) {
	return struct{}{}, nil
}

// Invoke returns an empty response for the registry composition test.
func (stubHandler[C]) Invoke(_ context.Context, _ C, _ any) (any, error) {
	return struct{}{}, nil
}

// NormalizeResponse returns the response unchanged for the registry composition test.
func (stubHandler[C]) NormalizeResponse(response any) (any, error) {
	return response, nil
}

// rawJSON returns a JSON raw message after checking that the fixture is valid JSON.
func rawJSON(t *testing.T, value string) jsontext.Value {
	t.Helper()

	raw := jsontext.Value(value)
	require.True(t, raw.IsValid())
	return raw
}

// decodePlan decodes JSONC-like test JSON through the same strict path as PlanHTTPCalls.
func decodePlan(t *testing.T, value string) Plan {
	t.Helper()

	handler := PlanHTTPCallsHandler[testHarness]{}
	decoded, err := handler.DecodeRequest(rawJSON(t, value))
	require.NoError(t, err)
	envelope, ok := decoded.(planRequest)
	require.True(t, ok)
	return envelope.Plan
}

// stringPtr returns a pointer to value.
func stringPtr(value string) *string {
	return &value
}

// getURL sends a GET request and closes the response body.
func getURL(t *testing.T, url string) {
	t.Helper()

	_, _ = getURLBody(t, url)
}

// getURLBody sends a GET request, reads the response body, and closes it.
func getURLBody(t *testing.T, url string) (string, int) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	return string(body), response.StatusCode
}

// twoCallPlan returns a two-request plan for ordering tests.
func twoCallPlan(ordering Ordering) Plan {
	return testPlan(
		ordering,
		testCall(http.MethodGet, "/first", testResponse(http.StatusOK)),
		testCall(http.MethodGet, "/second", testResponse(http.StatusOK)),
	)
}

// testPlan returns a plan with all fields initialized for lint compatibility.
func testPlan(ordering Ordering, calls ...CallExpectation) Plan {
	return Plan{Calls: calls, Ordering: ordering}
}

// testCall returns a call expectation with all fields initialized for lint compatibility.
func testCall(method, path string, response Response) CallExpectation {
	return CallExpectation{
		Name:           "",
		ExpectedCount:  1,
		CountMode:      "",
		Method:         method,
		Path:           path,
		Query:          nil,
		QueryMode:      "",
		Headers:        nil,
		HeadersMode:    "",
		HeadersPresent: nil,
		Body:           nil,
		BodySubset:     nil,
		RawBody:        nil,
		FormBody:       nil,
		FormBodySubset: nil,
		Response:       response,
	}
}

// testResponse returns a response with all fields initialized for lint compatibility.
func testResponse(status int) Response {
	return Response{Status: status, Headers: nil, Body: nil, RawBody: nil}
}
