package grpc

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"

	"github.com/n-r-w/itestkit/grpc/v2/internal/protojsonview"
	"github.com/n-r-w/itestkit/v2"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// HandlerSpec describes the handler spec contract for gRPC integration.
type HandlerSpec[C any] struct {
	// NewRequest allocates the message for request decoding.
	NewRequest func() proto.Message
	// NewResponse allocates the message for expectation decoding.
	NewResponse func() proto.Message
	// DecodeRequestJSON allows you to override the standard proto decode for request.
	//
	// This is necessary for fixture formats that require preliminary preparation of JSON
	// before `protojson.Unmarshal`, but want to keep the common handler scaffold.
	DecodeRequestJSON func(jsontext.Value, proto.Message) error
	// DecodeExpectedResponseJSON allows you to override the decode of the expected proto-response.
	DecodeExpectedResponseJSON func(jsontext.Value, proto.Message) error
	// Invoke calls the RPC with the decoded request.
	Invoke func(context.Context, C, proto.Message) (proto.Message, error)
	// NormalizeResponse optionally overrides the default protobuf JSON view.
	NormalizeResponse func(proto.Message) (any, error)
}

// NewHandlerSpec creates a type-safe handler spec.
func NewHandlerSpec[Req proto.Message, Resp proto.Message, C any](
	handlerName string,
	newRequest func() Req,
	newResponse func() Resp,
	invoke func(context.Context, C, Req) (Resp, error),
	normalize func(Resp) (any, error),
) HandlerSpec[C] {
	return HandlerSpec[C]{
		NewRequest: func() proto.Message {
			return newRequest()
		},
		NewResponse: func() proto.Message {
			return newResponse()
		},
		DecodeRequestJSON:          nil,
		DecodeExpectedResponseJSON: nil,
		Invoke: func(ctx context.Context, client C, request proto.Message) (proto.Message, error) {
			typedRequest, ok := request.(Req)
			if !ok {
				return nil, fmt.Errorf(
					"handler %s received invalid request type: got %T",
					handlerName,
					request,
				)
			}
			return invoke(ctx, client, typedRequest)
		},
		NormalizeResponse: func(response proto.Message) (any, error) {
			if normalize == nil {
				return NormalizeProtoMessage(response)
			}
			typedResponse, ok := response.(Resp)
			if !ok {
				return nil, fmt.Errorf(
					"handler %s received invalid response type: got %T",
					handlerName,
					response,
				)
			}
			return normalize(typedResponse)
		},
	}
}

// NewUnarySpec registers a unary RPC using the request and response pointer types.
func NewUnarySpec[
	Req any, Resp any, C any,
	PReq interface {
		*Req
		proto.Message
	},
	PResp interface {
		*Resp
		proto.Message
	},
](
	handlerName string,
	invoke func(context.Context, C, PReq) (PResp, error),
	normalize func(PResp) (any, error),
) HandlerSpec[C] {
	return NewHandlerSpec(
		handlerName,
		func() PReq { return new(Req) },
		func() PResp { return new(Resp) },
		invoke,
		normalize,
	)
}

// NewUnaryClientSpec registers an unbound generated method on a client extracted from the harness.
func NewUnaryClientSpec[
	Req any, Resp any, C any, Client any,
	PReq interface {
		*Req
		proto.Message
	},
	PResp interface {
		*Resp
		proto.Message
	},
](
	handlerName string,
	client func(C) Client,
	invoke func(Client, context.Context, PReq, ...grpc.CallOption) (PResp, error),
	normalize func(PResp) (any, error),
	opts ...grpc.CallOption,
) HandlerSpec[C] {
	// Keep the spec independent of later edits to the caller's option slice.
	options := slices.Clone(opts)
	return NewUnarySpec(handlerName, func(ctx context.Context, harness C, req PReq) (PResp, error) {
		return invoke(client(harness), ctx, req, options...)
	}, normalize)
}

// handlerAdapter adapts the HandlerSpec to the itestkit.Handler interface.
type handlerAdapter[C any] struct {
	spec HandlerSpec[C]
}

// compileTimeHandlerCheck verifies the implementation of itestkit.Handler.
var _ itestkit.Handler[any] = (*handlerAdapter[any])(nil)

// DecodeRequest decodes a JSON request into a proto-message.
func (adapter handlerAdapter[C]) DecodeRequest(raw jsontext.Value) (any, error) {
	request := adapter.spec.NewRequest()
	decodeJSON := adapter.spec.DecodeRequestJSON
	if decodeJSON == nil {
		decodeJSON = DecodeProtoJSON
	}
	if err := decodeJSON(raw, request); err != nil {
		return nil, err
	}
	return request, nil
}

// DecodeExpectedResponse decodes the expected response in the proto-message.
func (adapter handlerAdapter[C]) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	expected := adapter.spec.NewResponse()
	decodeJSON := adapter.spec.DecodeExpectedResponseJSON
	if decodeJSON == nil {
		decodeJSON = DecodeProtoJSON
	}
	if err := decodeJSON(raw, expected); err != nil {
		return nil, err
	}
	return expected, nil
}

// Invoke calls the gRPC handler.
func (adapter handlerAdapter[C]) Invoke(
	ctx context.Context,
	client C,
	request any,
) (any, error) {
	requestMessage, ok := request.(proto.Message)
	if !ok {
		return nil, fmt.Errorf("request type %T does not implement proto.Message", request)
	}
	return adapter.spec.Invoke(ctx, client, requestMessage)
}

// NormalizeResponse normalizes the response for comparison.
func (adapter handlerAdapter[C]) NormalizeResponse(response any) (any, error) {
	responseMessage, ok := response.(proto.Message)
	if !ok {
		return nil, fmt.Errorf("response type %T does not implement proto.Message", response)
	}
	if adapter.spec.NormalizeResponse == nil {
		return NormalizeProtoMessage(responseMessage)
	}
	return adapter.spec.NormalizeResponse(responseMessage)
}

// NormalizeProtoMessage converts the proto-message to DeepEqual-stable JSON.
//
// This allows full proto responses to be used in asserts without `reflect.DeepEqual` hooks
// on the internal details of protobuf structures.
func NormalizeProtoMessage(msg proto.Message) (any, error) {
	return protojsonview.NormalizeMessage(msg)
}

// NormalizeProtoMessageWithOptions projects protobuf JSON using exactly the supplied options.
func NormalizeProtoMessageWithOptions(msg proto.Message, opts protojson.MarshalOptions) (any, error) {
	return protojsonview.NormalizeMessageWithOptions(msg, opts)
}

// NormalizeValue projects composite Go values with JSON v2 tags and protobuf JSON for messages.
// Nil Go maps, slices, and message pointers become null. Cycles in Go containers
// or protobuf messages return an error; shared acyclic values are allowed.
func NormalizeValue(value any) (any, error) {
	return protojsonview.NormalizeValue(value)
}
