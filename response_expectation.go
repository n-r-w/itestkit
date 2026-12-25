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
	// decodedRootNull preserves explicit root null when a typed decoder returns a non-null Go value.
	decodedRootNull bool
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
		return &responseExpectation{value: expr, form: expectedTemplated, decodedRootNull: false}, nil
	}
	if validateErr := validateMatchTree(expr, mode, "$", false); validateErr != nil {
		return nil, validateErr
	}
	if mode == MatchModePartial || hasMatcher {
		return &responseExpectation{value: expr, form: expectedExpression, decodedRootNull: false}, nil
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
	return &responseExpectation{value: value, form: expectedDecoded, decodedRootNull: tree == nil}, nil
}

// constructResponseExpectation supports cases assembled directly in Go.
func constructResponseExpectation(response any, mode MatchMode) (*responseExpectation, error) {
	// Exact Go values are already decoded; only explicit JSON can author matchers.
	if mode != MatchModePartial && !isExplicitJSONExpectation(response, 0) {
		return &responseExpectation{value: response, form: expectedDecoded, decodedRootNull: false}, nil
	}
	tree, err := NormalizeJSONValue(response)
	if err != nil {
		return nil, err
	}
	marked, hasMatcher := markMatchers(tree)
	if hasMatcher || mode == MatchModePartial {
		if validateErr := validateMatchTree(marked, mode, "$", false); validateErr != nil {
			return nil, validateErr
		}
		return &responseExpectation{value: marked, form: expectedExpression, decodedRootNull: false}, nil
	}
	return &responseExpectation{value: response, form: expectedDecoded, decodedRootNull: false}, nil
}

// isExplicitJSONExpectation recognizes JSON syntax without asking opaque types to marshal.
func isExplicitJSONExpectation(value any, depth int) bool {
	// Bound traversal of potentially cyclic Go containers; the handler owns those values.
	const maxDepth = 128
	if depth > maxDepth {
		return false
	}
	switch node := value.(type) {
	case map[string]any:
		for _, child := range node {
			if !isExplicitJSONExpectation(child, depth+1) {
				return false
			}
		}
	case []any:
		for _, child := range node {
			if !isExplicitJSONExpectation(child, depth+1) {
				return false
			}
		}
	case jsontext.Value, JSONNumber, nil, bool, string, int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64, uintptr, float32, float64:
	default:
		return false
	}
	return true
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
	expect.value = value
	return evaluateExactResponse(expect, handler, actual)
}

// evaluateExactResponse materializes matchers before typed decoding, then compares canonical JSON.
func evaluateExactResponse[C any](expect responseExpectation, handler Handler[C], actual any) *stepFailure {
	expected := expect.value
	rootNull := expect.decodedRootNull
	if expect.form != expectedDecoded {
		// Check the resolved expression, not a matcher's materialized value or a decoder's zero value.
		rootNull = expected == nil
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
	if rootNull {
		normalized = nil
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
