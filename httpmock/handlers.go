package httpmock

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/n-r-w/itestkit/v2"
)

const (
	// PlanHTTPCallsHandlerName configures planned outbound HTTP calls.
	PlanHTTPCallsHandlerName = "PlanHTTPCalls"
	// AwaitHTTPCallsHandlerName checks planned HTTP calls during an await step.
	AwaitHTTPCallsHandlerName = "AwaitHTTPCalls"
	// VerifyHTTPCallsHandlerName checks planned HTTP calls during a verify step.
	VerifyHTTPCallsHandlerName = "VerifyHTTPCalls"
)

// serverProvider supplies a default mock for untargeted requests.
type serverProvider interface {
	HTTPMock() *Server
}

// namedServerProvider supplies a mock for a fixture target.
type namedServerProvider interface {
	HTTPMockByName(name string) (*Server, error)
}

// resolveServer chooses the provider contract required by the fixture target.
func resolveServer(harness any, target string) (*Server, error) {
	if target == "" {
		provider, ok := harness.(serverProvider)
		if !ok {
			return nil, errors.New("httpmock harness does not provide a default server")
		}
		server := provider.HTTPMock()
		if server == nil {
			return nil, errors.New("default httpmock server is nil")
		}
		return server, nil
	}

	provider, ok := harness.(namedServerProvider)
	if !ok {
		return nil, fmt.Errorf("httpmock harness does not provide named servers (target %q)", target)
	}
	server, err := provider.HTTPMockByName(target)
	if err != nil {
		return nil, fmt.Errorf("resolve httpmock target %q: %w", target, err)
	}
	if server == nil {
		return nil, fmt.Errorf("httpmock target %q returned a nil server", target)
	}
	return server, nil
}

// fixtureTarget names a server; an omitted or empty value selects the default.
type fixtureTarget string

// UnmarshalJSON accepts only a JSON string when the target is present.
func (target *fixtureTarget) UnmarshalJSON(raw []byte) error {
	if jsontext.Value(raw).Kind() != '"' {
		return errors.New("target must be a string")
	}
	return itestkit.DecodeStrictJSON(raw, (*string)(target))
}

// checkRequest selects a server for an await or verify step.
type checkRequest struct {
	// Target names a server; an empty value selects the default.
	Target fixtureTarget `json:"target,omitempty"`
}

// decodeCheckRequest preserves default dispatch when no check parameters are provided.
func decodeCheckRequest(raw jsontext.Value) (checkRequest, error) {
	var request checkRequest
	if len(raw) != 0 {
		if err := itestkit.DecodeStrictJSON(raw, &request); err != nil {
			return checkRequest{}, err
		}
	}
	return request, nil
}

// checkServer resolves the server for a previously decoded await or verify request.
func checkServer(harness, request any) (*Server, error) {
	envelope, ok := request.(checkRequest)
	if !ok {
		return nil, fmt.Errorf("httpmock check received invalid request type: %T", request)
	}
	return resolveServer(harness, string(envelope.Target))
}

// planRequest attaches dispatch information without changing the server's plan type.
type planRequest struct {
	// Plan is the flat HTTP call expectation in the request envelope.
	Plan `json:",inline"`
	// Target names a server; an empty value selects the default.
	Target fixtureTarget `json:"target,omitempty"`
}

// responseJSON projects fixture and actual responses to the core comparison tree.
type responseJSON struct{}

// DecodeExpectedResponse decodes the expected response without losing numeric lexemes.
func (responseJSON) DecodeExpectedResponse(raw jsontext.Value) (any, error) {
	return itestkit.DecodeExpectedJSON(raw)
}

// NormalizeResponse projects the response into the lossless JSON tree.
func (responseJSON) NormalizeResponse(response any) (any, error) {
	return itestkit.NormalizeJSONValue(response)
}

// PlanHTTPCallsHandler stores the HTTP call plan in the selected server.
type PlanHTTPCallsHandler[C any] struct{ responseJSON }

// Assert that the planning handler implements the core contract.
var _ itestkit.Handler[any] = PlanHTTPCallsHandler[any]{}

// DecodeRequest decodes and validates a planned HTTP call set and its target.
func (PlanHTTPCallsHandler[C]) DecodeRequest(raw jsontext.Value) (any, error) {
	var request planRequest
	if err := itestkit.DecodeStrictJSON(raw, &request); err != nil {
		return nil, err
	}
	if request.Calls == nil {
		return nil, errors.New("calls must be an array; use [] to plan zero calls")
	}
	plan, err := normalizePlan(request.Plan)
	if err != nil {
		return nil, err
	}
	request.Plan = plan
	return request, nil
}

// Invoke stores the plan in the selected case server.
func (PlanHTTPCallsHandler[C]) Invoke(ctx context.Context, client C, request any) (any, error) {
	envelope, ok := request.(planRequest)
	if !ok {
		return nil, fmt.Errorf("PlanHTTPCalls received invalid request type: %T", request)
	}
	server, err := resolveServer(client, string(envelope.Target))
	if err != nil {
		return nil, err
	}
	if planErr := server.Plan(ctx, envelope.Plan); planErr != nil {
		return nil, planErr
	}
	return &PlanHTTPCallsResponse{Planned: true, ExpectedCalls: expectedTotal(envelope.Calls)}, nil
}

// AwaitHTTPCallsHandler checks the current state of the selected server.
type AwaitHTTPCallsHandler[C any] struct{ responseJSON }

// Assert that the await handler implements the core contract.
var _ itestkit.Handler[any] = AwaitHTTPCallsHandler[any]{}

// DecodeRequest decodes an optional await target.
func (AwaitHTTPCallsHandler[C]) DecodeRequest(raw jsontext.Value) (any, error) {
	return decodeCheckRequest(raw)
}

// Invoke checks the current HTTP call state.
func (AwaitHTTPCallsHandler[C]) Invoke(ctx context.Context, client C, request any) (any, error) {
	server, err := checkServer(client, request)
	if err != nil {
		return nil, err
	}
	return server.Await(ctx)
}

// VerifyHTTPCallsHandler checks the final state of the selected server.
type VerifyHTTPCallsHandler[C any] struct{ responseJSON }

// Assert that the verify handler implements the core contract.
var _ itestkit.Handler[any] = VerifyHTTPCallsHandler[any]{}

// DecodeRequest decodes an optional verify target.
func (VerifyHTTPCallsHandler[C]) DecodeRequest(raw jsontext.Value) (any, error) {
	return decodeCheckRequest(raw)
}

// Invoke checks the final HTTP call state.
func (VerifyHTTPCallsHandler[C]) Invoke(ctx context.Context, client C, request any) (any, error) {
	server, err := checkServer(client, request)
	if err != nil {
		return nil, err
	}
	return server.Verify(ctx)
}
