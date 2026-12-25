package itestkit

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Matcher names reused by validation and evaluation.
const (
	presentMatcher       = "$present"
	absentMatcher        = "$absent"
	containsMatcher      = "$contains"
	regexMatcher         = "$matches"
	containsItemsMatcher = "$contains_items"
	nonEmptyMatcher      = "$not_empty"
	embeddedJSONMatcher  = "$json"
	instantMatcher       = "$same_instant"
	timestampMatcher     = "$rfc3339"
	notContainsMatcher   = "$not_contains"
	unorderedMatcher     = "$unordered"
)

// jsonMatcher represents an allowlisted matcher authored in an expectation.
// Ordinary maps from template substitution can never acquire this type.
type jsonMatcher struct {
	// name selects the matcher contract.
	name string
	// argument contains literals or nested matcher nodes.
	argument any
}

// markMatchers classifies matcher positions before templates can substitute data.
func markMatchers(node any) (any, bool) {
	switch node := node.(type) {
	case map[string]any:
		if len(node) == 1 {
			for key, arg := range node {
				if isMatcherName(key) {
					marked, _ := markMatchers(arg)
					return jsonMatcher{name: key, argument: marked}, true
				}
			}
		}
		result := make(map[string]any, len(node))
		found := false
		for key, val := range node {
			marked, matcher := markMatchers(val)
			result[key] = marked
			found = found || matcher
		}
		return result, found
	case []any:
		result := make([]any, len(node))
		found := false
		for i, val := range node {
			marked, matcher := markMatchers(val)
			result[i] = marked
			found = found || matcher
		}
		return result, found
	default:
		return node, false
	}
}

// isMatcherName is the allowlist; other dollar-prefixed names remain ordinary data.
func isMatcherName(key string) bool {
	switch key {
	case presentMatcher, absentMatcher, instantMatcher, timestampMatcher, regexMatcher, nonEmptyMatcher,
		containsMatcher, notContainsMatcher, unorderedMatcher, containsItemsMatcher, embeddedJSONMatcher:
		return true
	default:
		return false
	}
}

// validateMatchTree validates definitions independently of the shape or existence of actual data.
func validateMatchTree(node any, mode MatchMode, path string, field bool) error {
	switch node := node.(type) {
	case jsonMatcher:
		return node.validate(mode, path, field)
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(node)) {
			if err := validateMatchTree(node[key], mode, path+"."+key, true); err != nil {
				return err
			}
		}
	case []any:
		for i, item := range node {
			if err := validateMatchTree(item, mode, fmt.Sprintf("%s[%d]", path, i), false); err != nil {
				return err
			}
		}
	}
	return nil
}

// validate checks placement and argument shape before evaluation, including candidate matchers.
func (m jsonMatcher) validate(mode MatchMode, path string, field bool) error {
	switch m.name {
	case presentMatcher, absentMatcher, timestampMatcher, nonEmptyMatcher:
		return m.validateMarker(mode, path, field)
	case instantMatcher, regexMatcher, containsMatcher:
		return m.validateText(path)
	case notContainsMatcher:
		if _, ok := m.forbiddenSubstrings(); !ok {
			return m.invalid(path, "expected a string or non-empty array of strings")
		}
	case unorderedMatcher, containsItemsMatcher:
		if _, ok := m.argument.([]any); !ok {
			return m.invalid(path, "expected an array")
		}
		return validateMatchTree(m.argument, mode, path, false)
	case embeddedJSONMatcher:
		return validateMatchTree(m.argument, mode, path, false)
	}
	return nil
}

// validateMarker checks boolean arguments and field-only presence markers.
func (m jsonMatcher) validateMarker(mode MatchMode, path string, field bool) error {
	value, ok := m.argument.(bool)
	if !ok || !value {
		return m.invalid(path, "expected true")
	}
	if m.name == absentMatcher && mode != MatchModePartial {
		return fmt.Errorf("%s: absence marker is supported only in partial response mode", path)
	}
	if !field {
		switch m.name {
		case presentMatcher:
			return fmt.Errorf("%s: presence marker can be used only as an object field value", path)
		case absentMatcher:
			return fmt.Errorf("%s: absence marker can be used only as an object field value", path)
		}
	}
	return nil
}

// validateText checks textual arguments, including regex syntax and instant format.
func (m jsonMatcher) validateText(path string) error {
	value, ok := m.argument.(string)
	if !ok {
		return m.invalid(path, "expected a string")
	}
	switch m.name {
	case instantMatcher:
		if _, err := time.Parse(time.RFC3339Nano, value); err != nil {
			return m.invalid(path, err.Error())
		}
	case regexMatcher:
		if _, err := regexp.Compile(value); err != nil {
			return m.invalid(path, err.Error())
		}
	}
	return nil
}

// invalid reports an invalid expectation separately from a non-matching actual value.
func (m jsonMatcher) invalid(path, message string) error {
	return fmt.Errorf("%s: invalid %s matcher: %s", path, m.name, message)
}

// match evaluates a previously validated matcher.
func (m jsonMatcher) match(actual any, mode MatchMode, path string) error {
	switch m.name {
	case presentMatcher:
		return nil
	case nonEmptyMatcher:
		if nonEmptyJSON(actual) {
			return nil
		}
	case unorderedMatcher, containsItemsMatcher:
		return m.matchItems(actual, mode, path)
	case embeddedJSONMatcher:
		if value, ok := actual.(string); ok {
			tree, err := DecodeExpectedJSON(jsontext.Value(value))
			if err != nil {
				return fmt.Errorf("%s: $json: %w", path, err)
			}
			if _, matchErr := walkMatchTree(m.argument, tree, mode, path, true); matchErr != nil {
				return fmt.Errorf("%s: $json: %w", path, matchErr)
			}
			return nil
		}
	default:
		if value, ok := actual.(string); ok && m.matchText(value) {
			return nil
		}
	}
	return fmt.Errorf("%s: value does not match %s", path, m.name)
}

// matchText evaluates string-only matchers.
func (m jsonMatcher) matchText(actual string) bool {
	switch m.name {
	case notContainsMatcher:
		terms, _ := m.forbiddenSubstrings()
		return !slices.ContainsFunc(terms, func(term string) bool { return strings.Contains(actual, term) })
	case containsMatcher:
		return strings.Contains(actual, m.argument.(string))
	case regexMatcher:
		ok, _ := regexp.MatchString(m.argument.(string), actual)
		return ok
	case timestampMatcher:
		_, err := time.Parse(time.RFC3339Nano, actual)
		return err == nil
	case instantMatcher:
		want, _ := time.Parse(time.RFC3339Nano, m.argument.(string))
		got, err := time.Parse(time.RFC3339Nano, actual)
		return err == nil && want.Equal(got)
	default:
		return false
	}
}

// forbiddenSubstrings accepts either a single string or a nonempty string list.
func (m jsonMatcher) forbiddenSubstrings() ([]string, bool) {
	switch args := m.argument.(type) {
	case string:
		return []string{args}, true
	case []any:
		values := make([]string, len(args))
		for i, arg := range args {
			s, ok := arg.(string)
			if !ok {
				return nil, false
			}
			values[i] = s
		}
		return values, len(values) > 0
	default:
		return nil, false
	}
}

// matchItems builds a deterministic graph, then finds distinct actual partners.
func (m jsonMatcher) matchItems(actual any, mode MatchMode, path string) error {
	want := m.argument.([]any)
	got, ok := actual.([]any)
	if !ok || len(want) > len(got) || (m.name == unorderedMatcher && len(want) != len(got)) {
		return fmt.Errorf("%s: incompatible array for %s", path, m.name)
	}
	graph := make([][]int, len(want))
	for i, item := range want {
		for j, other := range got {
			if _, err := walkMatchTree(item, other, mode, path, true); err == nil {
				graph[i] = append(graph[i], j)
			}
		}
	}
	owners := make([]int, len(got)) // 0 is unmatched; other values are 1-based expected indexes.
	for i := range want {
		if !assignMatch(graph, owners, make([]bool, len(got)), i) {
			return fmt.Errorf("%s: %s has no distinct match for expected item %d", path, m.name, i)
		}
	}
	return nil
}

// assignMatch finds an augmenting path instead of committing to a greedy edge.
func assignMatch(graph [][]int, owners []int, seen []bool, want int) bool {
	for _, got := range graph[want] {
		if seen[got] {
			continue
		}
		seen[got] = true
		if owners[got] == 0 || assignMatch(graph, owners, seen, owners[got]-1) {
			owners[got] = want + 1
			return true
		}
	}
	return false
}

// nonEmptyJSON reports whether a string or collection has at least one element.
func nonEmptyJSON(value any) bool {
	switch value := value.(type) {
	case string:
		return value != ""
	case []any:
		return len(value) > 0
	case map[string]any:
		return len(value) > 0
	default:
		return false
	}
}
