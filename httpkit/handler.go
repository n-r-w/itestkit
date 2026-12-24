package httpkit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"

	"github.com/n-r-w/itestkit/v2"
)

//go:generate go tool mockgen -destination=handler_mock_test.go -package=httpkit . handlerProvider,cookieJarProvider,BodyNormalizer

// CallHandler executes an HTTP request on the selected transport.
type CallHandler[C any] struct {
	// config is assembled once and shared across cases.
	config config
}

// callHandlerContract checks the core handler interface.
var _ itestkit.Handler[any] = CallHandler[any]{}

// NewCallHandler configures CallHTTP.
func NewCallHandler[C any](options ...Option) CallHandler[C] {
	return CallHandler[C]{config: newConfig(options)}
}

// DecodeRequest decodes and validates a fixture before touching the harness.
func (CallHandler[C]) DecodeRequest(raw jsontext.Value) (any, error) {
	req := new(Request)
	if err := itestkit.DecodeStrictJSON(raw, req); err != nil {
		return nil, fmt.Errorf("decode HTTP request: %w", err)
	}
	if err := req.validate(); err != nil {
		return nil, err
	}
	return req, nil
}

// DecodeExpectedResponse decodes the expected lossless JSON tree.
func (CallHandler[C]) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	return itestkit.DecodeExpectedJSON(raw)
}

// Invoke executes the decoded HTTP request.
func (h CallHandler[C]) Invoke(ctx context.Context, harness C, value any) (any, error) {
	request, ok := value.(*Request)
	if !ok || request == nil {
		return nil, fmt.Errorf("CallHTTP received invalid request type: %T", value)
	}
	return h.config.call(ctx, harness, request, h.config.mode, nil)
}

// NormalizeResponse projects the response to a comparison tree.
func (CallHandler[C]) NormalizeResponse(response any) (any, error) {
	return itestkit.NormalizeJSONValue(response)
}

// call executes the shared HTTP pipeline and returns captured metadata and body.
func (c config) call(
	ctx context.Context, harness any, spec *Request, mode transportMode, stream *sseStream,
) (_ *Response, err error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout(spec.TimeoutMS, c.timeout))
	defer cancel()
	target, err := c.resolveTransport(harness, mode, spec.Wire)
	if err != nil {
		return nil, err
	}
	defer target.release()
	req, jar, err := c.prepareRequest(ctx, harness, spec, target, "")
	if err != nil {
		return nil, err
	}
	// A wait's derived request context may not yet reflect a close during signing.
	if stream != nil {
		if closed := stream.ctx.Err(); closed != nil {
			return nil, closed
		}
	}
	resp, err := target.execute(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close HTTP response body: %w", closeErr))
		}
	}()
	return c.captureResponse(resp, req.Method, spec, jar)
}

// BodyNormalizer optionally replaces the default body representation.
type BodyNormalizer interface {
	NormalizeHTTPBody(BodyNormalizationContext) (any, bool, error)
}

// BodyNormalizationContext is the input to a body normalizer.
type BodyNormalizationContext struct {
	// Request is the fixture request.
	Request Request
	// Response is an independent snapshot of response metadata.
	Response ResponseMeta
	// Body contains the decoded entity bytes.
	Body []byte
}

// ResponseMeta contains metadata available to a normalizer.
type ResponseMeta struct {
	// StatusCode is the HTTP status code.
	StatusCode int
	// Header contains the response headers.
	Header http.Header
}
