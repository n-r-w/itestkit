package httpmock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Server defaults and error response bodies.
const (
	defaultMaxRequestBodyBytes = int64(1024 * 1024)
	unexpectedRequestBody      = "unexpected httpmock request"
	requestBodyTooLargeBody    = "httpmock request body is too large"
)

// errRequestBodyTooLarge indicates that a request exceeds the capture limit.
var errRequestBodyTooLarge = errors.New("request body exceeds limit")

// Option changes server construction settings.
type Option func(*config)

// config holds the settings shared by handler and listener constructors.
type config struct {
	// maxRequestBodyBytes bounds the body recorded for each request.
	maxRequestBodyBytes int64
}

// WithMaxRequestBodyBytes sets the maximum recorded request body size.
func WithMaxRequestBodyBytes(size int64) Option {
	return func(cfg *config) {
		if size > 0 {
			cfg.maxRequestBodyBytes = size
		}
	}
}

// Server records HTTP requests and returns planned responses.
type Server struct {
	// mu protects the current plan and recorded requests.
	mu sync.Mutex
	// httpServer is the listener-backed server, if one was started.
	httpServer *httptest.Server
	// plan holds expected calls for the current case.
	plan Plan
	// planned distinguishes an installed zero-call plan from a fresh server.
	planned bool
	// observed holds requests recorded since the most recent Plan.
	observed []ObservedRequest
	// maxRequestBodyBytes bounds the body recorded for each request.
	maxRequestBodyBytes int64
	// passThrough handles matched requests instead of using their planned responses when set.
	passThrough http.Handler
}

// Assert that Server can be used as an in-process HTTP handler.
var _ http.Handler = (*Server)(nil)

// NewHandler creates an HTTP mock without starting a listener.
func NewHandler(opts ...Option) *Server {
	cfg := config{maxRequestBodyBytes: defaultMaxRequestBodyBytes}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	return &Server{
		mu:                  sync.Mutex{},
		httpServer:          nil,
		plan:                Plan{Calls: nil, Ordering: ""},
		planned:             false,
		observed:            nil,
		maxRequestBodyBytes: cfg.maxRequestBodyBytes,
		passThrough:         nil,
	}
}

// NewPassThroughHandler creates a listener-free mock that delegates matched requests to handler.
func NewPassThroughHandler(handler http.Handler, opts ...Option) *Server {
	server := NewHandler(opts...)
	server.passThrough = handler
	return server
}

// NewServer starts an HTTP mock server for one test case.
func NewServer(t *testing.T, opts ...Option) *Server {
	t.Helper()

	server := NewHandler(opts...)
	server.start(t)
	return server
}

// NewPassThroughServer starts an HTTP mock server that verifies requests and delegates matched calls to handler.
func NewPassThroughServer(t *testing.T, handler http.Handler, opts ...Option) *Server {
	t.Helper()

	server := NewPassThroughHandler(handler, opts...)
	server.start(t)
	return server
}

// start binds a listener and registers its cleanup with the test.
func (server *Server) start(t *testing.T) {
	t.Helper()

	cleanupOnce := sync.Once{}
	cleanup := func() {
		cleanupOnce.Do(func() {
			if server.httpServer != nil {
				server.httpServer.Close()
			}
		})
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			cleanup()
			panic(recovered)
		}
	}()

	server.httpServer = httptest.NewServer(server)
	t.Cleanup(cleanup)
}

// URL returns the mock server base URL, or an empty string when no listener was started.
func (server *Server) URL() string {
	if server.httpServer == nil {
		return ""
	}
	return server.httpServer.URL
}

// Plan stores planned HTTP calls.
func (server *Server) Plan(ctx context.Context, plan Plan) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("plan http calls: %w", err)
	}

	normalized, err := normalizePlan(plan)
	if err != nil {
		return err
	}

	server.mu.Lock()
	defer server.mu.Unlock()

	server.plan = normalized
	server.planned = true
	server.observed = server.observed[:0]

	return nil
}

// Await checks whether planned HTTP calls have happened yet.
func (server *Server) Await(_ context.Context) (CheckResult, error) {
	return server.checkPlan(false)
}

// Verify checks final HTTP call expectations.
func (server *Server) Verify(ctx context.Context) (CheckResult, error) {
	if err := ctx.Err(); err != nil {
		return CheckResult{}, fmt.Errorf("verify http calls: %w", err)
	}

	return server.checkPlan(true)
}

// checkPlan evaluates a snapshot but rejects servers without an explicit plan.
func (server *Server) checkPlan(final bool) (CheckResult, error) {
	server.mu.Lock()
	if !server.planned {
		server.mu.Unlock()
		return CheckResult{}, errors.New("httpmock server is unplanned; call Plan first")
	}
	plan := clonePlan(server.plan)
	observed := cloneObservedRequests(server.observed)
	server.mu.Unlock()

	return evaluate(plan, observed, final)
}

// ServeHTTP records HTTP requests and returns planned responses.
func (server *Server) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	originalBody := request.Body
	closeOriginalBody := originalBody != nil
	defer func() {
		if closeOriginalBody {
			_ = originalBody.Close()
		}
	}()

	observed, err := server.readObservedRequest(request)

	server.mu.Lock()
	server.observed = append(server.observed, observed)
	if err != nil {
		server.mu.Unlock()
		if server.httpServer != nil {
			// Avoid synchronous body draining on a live HTTP/1 keep-alive connection.
			closeOriginalBody = false
		}
		writer.Header().Set("Connection", "close")
		if errors.Is(err, errRequestBodyTooLarge) {
			http.Error(writer, requestBodyTooLargeBody, http.StatusRequestEntityTooLarge)
		} else {
			http.Error(writer, "httpmock could not read request body", http.StatusBadRequest)
		}
		return
	}
	plan := clonePlan(server.plan)
	observedSnapshot := cloneObservedRequests(server.observed)
	server.mu.Unlock()

	response, matched := responseForRequest(plan, observedSnapshot, observed)
	if !matched {
		writer.WriteHeader(http.StatusInternalServerError)
		_, _ = writer.Write([]byte(unexpectedRequestBody))
		return
	}

	if server.passThrough != nil {
		request.Body = io.NopCloser(bytes.NewReader([]byte(observed.Body)))
		server.passThrough.ServeHTTP(writer, request)
		return
	}

	writePlannedResponse(writer, response)
}

// readObservedRequest captures request metadata even when the body cannot be read.
func (server *Server) readObservedRequest(request *http.Request) (ObservedRequest, error) {
	body, err := readBoundedBody(request.Body, server.maxRequestBodyBytes)
	observed := ObservedRequest{
		Method:    request.Method,
		Path:      request.URL.Path,
		Query:     cloneValues(request.URL.Query()),
		Headers:   cloneHeader(request.Header),
		Body:      string(body),
		BodyError: "",
	}
	if err != nil {
		observed.BodyError = err.Error()
	}
	return observed, err
}

// readBoundedBody reads up to limit bytes and rejects bodies larger than the capture limit.
// The caller owns closing reader after recording the observation.
func readBoundedBody(reader io.Reader, limit int64) ([]byte, error) {
	if reader == nil {
		return nil, nil
	}

	source := reader
	if limit < math.MaxInt64 {
		source = io.LimitReader(reader, limit+1)
	}
	body, err := io.ReadAll(source)
	// Report a proven size violation before any trailing read or framing error.
	if int64(len(body)) > limit {
		return nil, errRequestBodyTooLarge
	}
	if err != nil {
		return nil, fmt.Errorf("read request body: %w", err)
	}

	return body, nil
}

func writePlannedResponse(writer http.ResponseWriter, response Response) {
	for name, values := range response.Headers {
		for _, value := range values {
			writer.Header().Add(name, value)
		}
	}
	writer.WriteHeader(response.Status)

	body := responseBodyBytes(response)
	if len(body) == 0 {
		return
	}
	_, _ = io.Copy(writer, bytes.NewReader(body))
}
