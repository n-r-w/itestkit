package itestkit

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
)

// expectationForm identifies how a fixture expectation is prepared for comparison.
type expectationForm int

// A response is decoded by its handler, a static JSON expression, or runtime-bound JSON.
const (
	expectedDecoded expectationForm = iota
	expectedExpression
	expectedTemplated
)

// responseExpectation describes a loaded response comparison. Its pointer also
// represents presence, even when the expected response itself is JSON null.
type responseExpectation struct {
	// value contains either the handler's decoded value or a compiled expression tree.
	value any
	// form selects the remaining work, if any, before comparison.
	form expectationForm
}

// loadResponseExpectation implements the load half of the exact/partial evaluation matrix.
func loadResponseExpectation[C any](raw jsontext.Value, mode MatchMode, handler Handler[C],
) (*responseExpectation, error) {
	tree, err := DecodeExpectedJSON(raw)
	if err != nil {
		return nil, err
	}
	marked, hasMatcher := markMatchers(tree)
	var compiler templateCompiler
	expr, err := compiler.compile(marked)
	if err != nil {
		return nil, err
	}
	if compiler.dynamic {
		return &responseExpectation{value: expr, form: expectedTemplated}, nil
	}
	if validateErr := validateMatchTree(expr, mode, "$", false); validateErr != nil {
		return nil, validateErr
	}
	if mode == MatchModePartial || hasMatcher {
		return &responseExpectation{value: expr, form: expectedExpression}, nil
	}
	if compiler.escaped {
		raw, err = json.Marshal(expr, json.Deterministic(true))
		if err != nil {
			return nil, err
		}
	}
	value, err := handler.DecodeExpectedResponse(raw)
	if err != nil {
		return nil, err
	}
	return &responseExpectation{value: value, form: expectedDecoded}, nil
}

// resolved binds a templated expectation and validates resolved matcher arguments.
func (expect responseExpectation) resolved(mode MatchMode, outputs map[string]any) (any, error) {
	if expect.form != expectedTemplated {
		return expect.value, nil
	}
	value, err := resolveTemplateTree(expect.value, outputs)
	if err != nil {
		return nil, fmt.Errorf("resolve expectation: %w", err)
	}
	if validateErr := validateMatchTree(value, mode, "$", false); validateErr != nil {
		return nil, validateErr
	}
	return value, nil
}

// evaluateResponse is shared by step and case expectations. Matcher misses
// remain distinguishable from invalid templates, decoding, or normalization.
func evaluateResponse[C any](expect responseExpectation, mode MatchMode, handler Handler[C], actual any,
	outputs map[string]any,
) *stepFailure {
	value, err := expect.resolved(mode, outputs)
	if err != nil {
		return newStepFailure(failureFramework, err)
	}
	if mode == MatchModePartial {
		if matchErr := compareJSONTree(value, actual, mode); matchErr != nil {
			return newStepFailure(failureExpectation, fmt.Errorf("response partial mismatch: %w", matchErr))
		}
		return nil
	}
	return evaluateExactResponse(expect.form, handler, value, actual)
}

// evaluateExactResponse materializes matchers before typed decoding, then compares canonical JSON.
func evaluateExactResponse[C any](form expectationForm, handler Handler[C], expected, actual any) *stepFailure {
	if form != expectedDecoded {
		materialized, err := walkMatchTree(expected, actual, MatchModeExact, "$", false)
		if err != nil {
			return newStepFailure(failureExpectation, err)
		}
		expected, err = decodeMaterializedResponse(handler, materialized)
		if err != nil {
			return newStepFailure(failureFramework, err)
		}
	}
	normalized, err := handler.NormalizeResponse(expected)
	if err != nil {
		return newStepFailure(failureFramework, fmt.Errorf("normalize expected response: %w", err))
	}
	want, err := NormalizeJSONValue(normalized)
	if err != nil {
		return newStepFailure(failureFramework, fmt.Errorf("project expected response: %w", err))
	}
	if matchErr := compareJSONTree(want, actual, MatchModeExact); matchErr != nil {
		diff, diffErr := jsonLikeDiff(want, actual)
		if diffErr != nil {
			return newStepFailure(failureExpectation, fmt.Errorf("response mismatch: %w", matchErr))
		}
		return newStepFailure(failureExpectation, fmt.Errorf("response mismatch (-want +got):\n%s", diff))
	}
	return nil
}

// decodeMaterializedResponse binds the literal expression to a handler's protocol type.
func decodeMaterializedResponse[C any](handler Handler[C], value any) (any, error) {
	raw, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("encode materialized expectation: %w", err)
	}
	decoded, err := handler.DecodeExpectedResponse(raw)
	if err != nil {
		return nil, fmt.Errorf("decode expected response: %w", err)
	}
	return decoded, nil
}

// errorExpectation describes a canonical status and an optional literal message substring.
type errorExpectation struct {
	// code is resolved by the loader's status codec.
	code string
	// messageContains restricts the inspector's message if nonempty.
	messageContains string
}

// match asks the inspector to classify just the original invocation error.
func (want errorExpectation) match(inspector ErrorInspector, invocationErr error) error {
	if invocationErr == nil {
		return fmt.Errorf("expected error code %q, got nil", want.code)
	}
	code, msg, ok := inspector.FromError(invocationErr)
	if !ok {
		return fmt.Errorf("cannot inspect invocation error for code %q: %w", want.code, invocationErr)
	}
	if code != want.code {
		return fmt.Errorf("expected error code %q, got %q: %w", want.code, code, invocationErr)
	}
	if !strings.Contains(msg, want.messageContains) {
		return fmt.Errorf("expected error message to contain %q, got %q", want.messageContains, msg)
	}
	return nil
}
