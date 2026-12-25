package itestkit

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
)

// jsonHandler adapts typed requests and responses behind Handler.
type jsonHandler[C, Req, Resp any] struct {
	invoke func(context.Context, C, Req) (Resp, error)
}

// jsonHandlerCheck verifies the typed adapter contract.
var _ Handler[any] = jsonHandler[any, any, any]{}

// JSONHandler adapts a typed function to the JSON handler contract.
func JSONHandler[C, Req, Resp any](fn func(context.Context, C, Req) (Resp, error)) Handler[C] {
	return jsonHandler[C, Req, Resp]{invoke: fn}
}

// BindComponent adapts a method on a component extracted from the case harness.
func BindComponent[C, Sub, Req, Resp any](
	extract func(C) Sub, fn func(Sub, context.Context, Req) (Resp, error),
) Handler[C] {
	return JSONHandler(func(ctx context.Context, harness C, request Req) (Resp, error) {
		return fn(extract(harness), ctx, request)
	})
}

// DecodeRequest decodes a fixture request into the function's request type.
func (h jsonHandler[C, Req, Resp]) DecodeRequest(raw jsontext.Value) (any, error) {
	var req Req
	if err := DecodeStrictJSON(raw, &req); err != nil {
		return nil, err
	}
	return req, nil
}

// DecodeExpectedResponse accepts the lossless fixture tree, not the response's Go type.
func (h jsonHandler[C, Req, Resp]) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	return DecodeExpectedJSON(raw)
}

// Invoke passes a previously decoded request to the typed function.
func (h jsonHandler[C, Req, Resp]) Invoke(ctx context.Context, harness C, request any) (any, error) {
	var req Req
	if request == nil && any(req) == nil {
		return h.invoke(ctx, harness, req)
	}
	typed, ok := request.(Req)
	if !ok {
		return nil, fmt.Errorf("expected request type %T, got %T", req, request)
	}
	return h.invoke(ctx, harness, typed)
}

// NormalizeResponse projects the response to the comparison tree.
func (h jsonHandler[C, Req, Resp]) NormalizeResponse(response any) (any, error) {
	return NormalizeJSONValue(response)
}
