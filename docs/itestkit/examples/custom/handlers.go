package custom

import (
	"context"
	"encoding/json/jsontext"
	"fmt"

	"github.com/n-r-w/itestkit/v2"
)

// setPrefixHandler binds step JSON to the client's SetPrefix method.
type setPrefixHandler struct{}

var _ itestkit.Handler[*echoClient] = (*setPrefixHandler)(nil)

// DecodeRequest builds the request for prepare steps.
func (setPrefixHandler) DecodeRequest(raw jsontext.Value) (any, error) {
	request := &setPrefixRequest{Prefix: ""}
	if err := itestkit.DecodeStrictJSON(raw, request); err != nil {
		return nil, fmt.Errorf("decode SetPrefix request: %w", err)
	}
	return request, nil
}

// DecodeExpectedResponse prepares the expected response, even if it is unused.
func (setPrefixHandler) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	response := &setPrefixResponse{}
	if len(raw) == 0 {
		return response, nil
	}
	if err := itestkit.DecodeStrictJSON(raw, response); err != nil {
		return nil, fmt.Errorf("decode SetPrefix response: %w", err)
	}
	return response, nil
}

// Invoke calls the client method and validates request type.
func (setPrefixHandler) Invoke(ctx context.Context, client *echoClient, request any) (any, error) {
	typedRequest, ok := request.(*setPrefixRequest)
	if !ok {
		return nil, fmt.Errorf("SetPrefix received invalid request type: %T", request)
	}
	return client.SetPrefix(ctx, typedRequest)
}

// NormalizeResponse returns the response unchanged because it is already stable.
func (setPrefixHandler) NormalizeResponse(response any) (any, error) {
	return response, nil
}

// echoHandler binds JSON to the Echo action step.
type echoHandler struct{}

var _ itestkit.Handler[*echoClient] = (*echoHandler)(nil)

// DecodeRequest prepares the request for Echo.
func (echoHandler) DecodeRequest(raw jsontext.Value) (any, error) {
	request := &echoRequest{Message: ""}
	if err := itestkit.DecodeStrictJSON(raw, request); err != nil {
		return nil, fmt.Errorf("decode Echo request: %w", err)
	}
	return request, nil
}

// DecodeExpectedResponse prepares the expected response for comparison.
func (echoHandler) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	response := &echoResponse{Message: ""}
	if err := itestkit.DecodeStrictJSON(raw, response); err != nil {
		return nil, fmt.Errorf("decode Echo response: %w", err)
	}
	return response, nil
}

// Invoke executes the action call and validates input request type.
func (echoHandler) Invoke(ctx context.Context, client *echoClient, request any) (any, error) {
	typedRequest, ok := request.(*echoRequest)
	if !ok {
		return nil, fmt.Errorf("Echo received invalid request type: %T", request)
	}
	return client.Echo(ctx, typedRequest)
}

// NormalizeResponse returns Echo response as a JSON-like object for exact and partial comparison.
func (echoHandler) NormalizeResponse(response any) (any, error) {
	typedResponse, ok := response.(*echoResponse)
	if !ok {
		return nil, fmt.Errorf("Echo received invalid response type: %T", response)
	}
	return map[string]any{"message": typedResponse.Message}, nil
}

// publishEventHandler binds the publish step to event publication in the mock event flow.
type publishEventHandler struct{}

var _ itestkit.Handler[*echoClient] = (*publishEventHandler)(nil)

// DecodeRequest decodes the publish request JSON.
func (publishEventHandler) DecodeRequest(raw jsontext.Value) (any, error) {
	request := &publishEventRequest{Message: ""}
	if err := itestkit.DecodeStrictJSON(raw, request); err != nil {
		return nil, fmt.Errorf("decode PublishEvent request: %w", err)
	}

	return request, nil
}

// DecodeExpectedResponse decodes the expected publish-step result.
func (publishEventHandler) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	response := &publishEventResponse{EventID: ""}
	if len(raw) == 0 {
		return response, nil
	}

	if err := itestkit.DecodeStrictJSON(raw, response); err != nil {
		return nil, fmt.Errorf("decode PublishEvent response: %w", err)
	}

	return response, nil
}

// Invoke publishes an event through the client.
func (publishEventHandler) Invoke(ctx context.Context, client *echoClient, request any) (any, error) {
	typedRequest, ok := request.(*publishEventRequest)
	if !ok {
		return nil, fmt.Errorf("PublishEvent received invalid request type: %T", request)
	}

	return client.PublishEvent(ctx, typedRequest)
}

// NormalizeResponse returns the publish response unchanged.
func (publishEventHandler) NormalizeResponse(response any) (any, error) {
	return response, nil
}

// awaitProcessedHandler binds the await step to polling processing state.
type awaitProcessedHandler struct{}

var _ itestkit.Handler[*echoClient] = (*awaitProcessedHandler)(nil)

// DecodeRequest decodes await polling parameters.
func (awaitProcessedHandler) DecodeRequest(raw jsontext.Value) (any, error) {
	request := &awaitProcessedRequest{EventID: ""}
	if err := itestkit.DecodeStrictJSON(raw, request); err != nil {
		return nil, fmt.Errorf("decode AwaitProcessed request: %w", err)
	}

	return request, nil
}

// DecodeExpectedResponse decodes the expected await-step state.
func (awaitProcessedHandler) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	response := &awaitProcessedResponse{State: ""}
	if len(raw) == 0 {
		return response, nil
	}

	if err := itestkit.DecodeStrictJSON(raw, response); err != nil {
		return nil, fmt.Errorf("decode AwaitProcessed response: %w", err)
	}

	return response, nil
}

// Invoke polls processing state and returns an error until ready.
func (awaitProcessedHandler) Invoke(ctx context.Context, client *echoClient, request any) (any, error) {
	typedRequest, ok := request.(*awaitProcessedRequest)
	if !ok {
		return nil, fmt.Errorf("AwaitProcessed received invalid request type: %T", request)
	}

	return client.AwaitProcessed(ctx, typedRequest)
}

// NormalizeResponse returns the await response unchanged.
func (awaitProcessedHandler) NormalizeResponse(response any) (any, error) {
	return response, nil
}
