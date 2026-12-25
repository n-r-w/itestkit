package httpkit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"

	"github.com/n-r-w/itestkit/v2"
)

// openSSEHandler restricts the stream-opening preset to non-await steps.
type openSSEHandler[C any] struct{ itestkit.Handler[C] }

// openSSEStepKindContract verifies load-time and runtime validation is available.
var (
	_ itestkit.Handler[any]      = openSSEHandler[any]{}
	_ itestkit.StepKindValidator = openSSEHandler[any]{}
)

// ValidateStepKind prevents automatic retries from reopening a stream.
func (openSSEHandler[C]) ValidateStepKind(kind itestkit.StepKind) error {
	if kind == itestkit.StepKindAwait {
		return fmt.Errorf("%s does not support await", OpenSSEHandlerName)
	}
	return nil
}

// openSSERequest specifies the stream name, HTTP handshake and operation budget.
type openSSERequest struct {
	// Name reserves a unique name within the case.
	Name string `json:"name"`
	// Request supplies the HTTP handshake options.
	Request *Request `json:"request"`
	// TimeoutMS overrides the handshake deadline.
	TimeoutMS int `json:"timeout_ms"`
}

// UnmarshalJSON validates the stream name, nested HTTP request and handshake budget.
func (r *openSSERequest) UnmarshalJSON(raw []byte) error {
	type fixture openSSERequest
	var spec fixture
	if err := itestkit.DecodeStrictJSON(jsontext.Value(raw), &spec); err != nil {
		return err
	}
	if err := validateStreamName(spec.Name); err != nil {
		return err
	}
	if spec.Request == nil {
		return errors.New("OpenSSE request is required")
	}
	if err := spec.Request.validate(); err != nil {
		return err
	}
	if err := validateTimeout(spec.TimeoutMS); err != nil {
		return err
	}
	*r = openSSERequest(spec)
	return nil
}

// streamResult identifies the stream affected by an operation.
type streamResult struct {
	// Name is the case-local stream name.
	Name string `json:"name"`
}

// openSSE uses a bounded handshake but transfers a case-lifetime body to the stream store.
func (c config) openSSE(ctx context.Context, harness any, spec openSSERequest) (result streamResult, err error) {
	streams, err := c.resolveStreams(harness)
	if err != nil {
		return result, err
	}
	timeout := operationTimeout(spec.TimeoutMS, operationTimeout(spec.Request.TimeoutMS, c.timeout))
	ctx, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	stream, err := streams.reserve(spec.Name)
	if err != nil {
		return result, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, streams.retire(spec.Name, stream))
		}
	}()
	if handshakeErr := c.handshake(ctx, harness, stream, spec.Request); handshakeErr != nil {
		return result, handshakeErr
	}
	return streamResult{Name: spec.Name}, nil
}

// handshake manages request and response ownership until the stream accepts the body.
func (c config) handshake(ctx context.Context, harness any, stream *sseStream, spec *Request) (err error) {
	guard := guardOperation(ctx, stream)
	target, err := c.resolveTransport(harness, live, spec.Wire)
	if err != nil {
		if expiry := guard.finish(ctx, stream); expiry != nil {
			return expiry
		}
		return err
	}
	client := *target.client
	client.Timeout = 0
	target.client = &client
	// On success the stream owns the body and any cloned connection pool.
	var response *http.Response
	defer func() {
		if err != nil {
			if response != nil {
				err = errors.Join(err, closeResponseBody(response.Body))
			}
			target.release()
		}
	}()
	response, err = c.executeHandshake(ctx, harness, stream, spec, target)
	if expiry := guard.finish(ctx, stream); expiry != nil {
		return expiry
	}
	if err != nil {
		return err
	}
	return stream.install(response, target.release)
}

// executeHandshake executes the outbound request and validates the SSE response headers.
func (c config) executeHandshake(
	ctx context.Context, harness any, stream *sseStream, spec *Request, target transport,
) (*http.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, jar, err := c.prepareRequest(ctx, harness, spec, target, eventStreamMediaType)
	if err != nil {
		return nil, err
	}
	// Preparation may cancel the operation before its guard cancels the stream.
	if expiry := ctx.Err(); expiry != nil {
		return nil, expiry
	}
	resp, err := target.execute(req.WithContext(stream.ctx))
	if err != nil {
		return nil, err
	}
	if jar != nil {
		jar.store(resp.Cookies())
	}
	if resp.StatusCode != http.StatusOK || responseMediaType(resp.Header) != eventStreamMediaType {
		return resp, fmt.Errorf("invalid SSE handshake: status %d, Content-Type %q",
			resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	return resp, nil
}
