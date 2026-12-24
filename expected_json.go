package itestkit

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// MatchMode selects how expected JSON is compared with actual JSON-safe data.
type MatchMode string

const (
	// MatchModeExact compares complete JSON structures.
	MatchModeExact MatchMode = "exact"
	// MatchModePartial compares expected object fields as a subset.
	MatchModePartial MatchMode = "partial"
)

// DecodeExpectedJSON decodes arbitrary JSON into an owned, lossless tree.
func DecodeExpectedJSON(raw jsontext.Value) (any, error) { return decodeJSONTree(raw) }

// ValidateExpectedJSON normalizes expected JSON and validates matcher definitions and placement for mode.
func ValidateExpectedJSON(expected any, mode MatchMode) error {
	_, err := prepareExpectedJSON(expected, mode)
	return err
}

// MatchExpectedJSON compares canonical JSON values and fixture-authored matchers.
func MatchExpectedJSON(expected, actual any, mode MatchMode) error {
	want, err := prepareExpectedJSON(expected, mode)
	if err != nil {
		return err
	}
	got, err := NormalizeJSONValue(actual)
	if err != nil {
		return fmt.Errorf("normalize actual JSON: %w", err)
	}
	return compareJSONTree(want, got, mode)
}

// prepareExpectedJSON validates mode and returns a normalized, matcher-marked expectation tree.
func prepareExpectedJSON(expected any, mode MatchMode) (any, error) {
	if mode != MatchModeExact && mode != MatchModePartial {
		return nil, fmt.Errorf("unsupported match mode %q", mode)
	}
	want, err := NormalizeJSONValue(expected)
	if err != nil {
		return nil, fmt.Errorf("normalize expected JSON: %w", err)
	}
	want, _ = markMatchers(want)
	if validateErr := validateMatchTree(want, mode, "$", false); validateErr != nil {
		return nil, validateErr
	}
	return want, nil
}

// compareJSONTree compares a compiled expectation or a literal canonical tree.
func compareJSONTree(expected, actual any, mode MatchMode) error {
	if _, err := walkMatchTree(expected, actual, mode, "$", true); err != nil {
		return fmt.Errorf("json mismatch: %w", err)
	}
	return nil
}

// walkMatchTree checks matchers and returns a literal tree. When checking only
// matchers, ordinary values are preserved for the handler's typed decoder.
func walkMatchTree(expected, actual any, mode MatchMode, path string, checkLiterals bool) (any, error) {
	switch want := expected.(type) {
	case jsonMatcher:
		return actual, want.match(actual, mode, path)
	case map[string]any:
		got, ok := actual.(map[string]any)
		if !ok && checkLiterals {
			return nil, fmt.Errorf("%s: type mismatch: expected object, got %T", path, actual)
		}
		return walkMatchObject(want, got, mode, path, checkLiterals)
	case []any:
		got, ok := actual.([]any)
		if !ok && checkLiterals {
			return nil, fmt.Errorf("%s: type mismatch: expected array, got %T", path, actual)
		}
		if checkLiterals && len(want) != len(got) {
			return nil, fmt.Errorf("%s: array length mismatch: expected %d, got %d", path, len(want), len(got))
		}
		return walkMatchArray(want, got, mode, path, checkLiterals)
	default:
		// Only JSON scalars reach this branch; an actual container has a different dynamic type.
		if checkLiterals && expected != actual {
			return nil, fmt.Errorf("%s: value mismatch: expected %s, got %s",
				path, describeJSONValue(expected), describeJSONValue(actual))
		}
		return expected, nil
	}
}

// describeJSONValue distinguishes JSON strings, nulls and unquoted scalar tokens in diagnostics.
func describeJSONValue(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case string:
		return strconv.Quote(value)
	default:
		return fmt.Sprint(value)
	}
}

// walkMatchObject handles field presence before comparing or materializing children.
func walkMatchObject(want, got map[string]any, mode MatchMode, path string, checkLiterals bool,
) (map[string]any, error) {
	result := make(map[string]any, len(want))
	for _, key := range slices.Sorted(maps.Keys(want)) {
		fieldPath := path + "." + key
		actual, found := got[key]
		matcher, isMatcher := want[key].(jsonMatcher)
		if isMatcher && matcher.name == absentMatcher {
			if found {
				return nil, fmt.Errorf("%s: field must be absent", fieldPath)
			}
			continue
		}
		if !found && isMatcher && matcher.name == presentMatcher {
			return nil, fmt.Errorf("%s: field must be present", fieldPath)
		}
		if !found && (checkLiterals || isMatcher) {
			return nil, fmt.Errorf("%s: missing field", fieldPath)
		}
		value, err := walkMatchTree(want[key], actual, mode, fieldPath, checkLiterals)
		if err != nil {
			return nil, err
		}
		result[key] = value
	}
	if checkLiterals && mode == MatchModeExact && len(want) != len(got) {
		return nil, fmt.Errorf("%s: unexpected object fields", path)
	}
	return result, nil
}

// walkMatchArray checks ordered elements, leaving length checks to its caller.
func walkMatchArray(want, got []any, mode MatchMode, path string, checkLiterals bool) ([]any, error) {
	result := make([]any, len(want))
	for i, item := range want {
		var actual any
		if i < len(got) {
			actual = got[i]
		}
		value, err := walkMatchTree(item, actual, mode, fmt.Sprintf("%s[%d]", path, i), checkLiterals)
		if err != nil {
			return nil, err
		}
		result[i] = value
	}
	return result, nil
}
