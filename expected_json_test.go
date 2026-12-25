package itestkit

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDecodeExpectedJSON_PreservesMarkersAndNumberLexemes verifies that custom handlers can decode matcher templates as JSON-safe values.
func TestDecodeExpectedJSON_PreservesMarkersAndNumberLexemes(t *testing.T) {
	t.Parallel()

	// Act
	expected, err := DecodeExpectedJSON(jsontext.Value(`{"token":{"$present":true},"price":1.20,"id":9007199254740993}`))

	// Assert
	require.NoError(t, err)
	require.Equal(t, map[string]any{
		"token": map[string]any{"$present": true},
		"price": JSONNumber("1.20"),
		"id":    JSONNumber("9007199254740993"),
	}, expected)
}

// TestMatchExpectedJSON_ExactMode verifies full structure matching with presence markers.
func TestMatchExpectedJSON_ExactMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		expected      any
		actual        any
		errorContains string
	}{
		{
			name:          "present marker accepts any value including null",
			expected:      mustDecodeExpectedJSON(t, `{"id":"1","password":{"$present":true},"expires_at":{"$present":true}}`),
			actual:        mustDecodeExpectedJSON(t, `{"id":"1","password":null,"expires_at":"2026-06-29T12:00:00Z"}`),
			errorContains: "",
		},
		{
			name:          "rfc3339 matcher accepts valid date-time",
			expected:      mustDecodeExpectedJSON(t, `{"id":"1","generated_at":{"$rfc3339":true}}`),
			actual:        mustDecodeExpectedJSON(t, `{"id":"1","generated_at":"2026-03-01T00:00:00+03:00"}`),
			errorContains: "",
		},
		{
			name:          "extra actual field fails",
			expected:      mustDecodeExpectedJSON(t, `{"id":"1"}`),
			actual:        mustDecodeExpectedJSON(t, `{"id":"1","extra":true}`),
			errorContains: "json mismatch",
		},
		{
			name:          "absent marker is forbidden",
			expected:      mustDecodeExpectedJSON(t, `{"deleted_at":{"$absent":true}}`),
			actual:        mustDecodeExpectedJSON(t, `{}`),
			errorContains: "$.deleted_at: absence marker is supported only in partial response mode",
		},
		{
			name:          "presence marker is allowed only as object field value",
			expected:      mustDecodeExpectedJSON(t, `[{"$present":true}]`),
			actual:        mustDecodeExpectedJSON(t, `["any"]`),
			errorContains: "$[0]: presence marker can be used only as an object field value",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := MatchExpectedJSON(tt.expected, tt.actual, MatchModeExact)
			if tt.errorContains == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.errorContains)
		})
	}
}

// TestMatchExpectedJSON_PartialMode verifies subset object matching with absence and presence markers.
func TestMatchExpectedJSON_PartialMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		expected      any
		actual        any
		errorContains string
	}{
		{
			name:          "object fields are subset",
			expected:      mustDecodeExpectedJSON(t, `{"profile":{"email":"a@example.test"}}`),
			actual:        mustDecodeExpectedJSON(t, `{"id":"1","profile":{"email":"a@example.test","name":"Ann"}}`),
			errorContains: "",
		},
		{
			name:          "absent marker accepts missing field",
			expected:      mustDecodeExpectedJSON(t, `{"deleted_at":{"$absent":true}}`),
			actual:        mustDecodeExpectedJSON(t, `{"id":"1"}`),
			errorContains: "",
		},
		{
			name:          "rfc3339 matcher rejects invalid date-time",
			expected:      mustDecodeExpectedJSON(t, `{"generated_at":{"$rfc3339":true}}`),
			actual:        mustDecodeExpectedJSON(t, `{"generated_at":"2026-03-01 00:00:00+03:00"}`),
			errorContains: "$rfc3339",
		},
		{
			name:          "absent marker rejects null field",
			expected:      mustDecodeExpectedJSON(t, `{"deleted_at":{"$absent":true}}`),
			actual:        mustDecodeExpectedJSON(t, `{"deleted_at":null}`),
			errorContains: "$.deleted_at: field must be absent",
		},
		{
			name:          "missing regular field reports path",
			expected:      mustDecodeExpectedJSON(t, `{"profile":{"email":"a@example.test"}}`),
			actual:        mustDecodeExpectedJSON(t, `{"profile":{}}`),
			errorContains: "$.profile.email: missing field",
		},
		{
			name:          "arrays require exact length",
			expected:      mustDecodeExpectedJSON(t, `{"items":[{"id":1}]}`),
			actual:        mustDecodeExpectedJSON(t, `{"items":[{"id":1},{"id":2}]}`),
			errorContains: "$.items: array length mismatch",
		},
		{
			name:          "scalars use strict equality",
			expected:      mustDecodeExpectedJSON(t, `{"enabled":true}`),
			actual:        mustDecodeExpectedJSON(t, `{"enabled":"true"}`),
			errorContains: "$.enabled: value mismatch",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := MatchExpectedJSON(tt.expected, tt.actual, MatchModePartial)
			if tt.errorContains == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.errorContains)
		})
	}
}

// TestMatchExpectedJSON_RejectsUnsupportedMode verifies that callers cannot silently get exact matching for a misspelled mode.
func TestMatchExpectedJSON_RejectsUnsupportedMode(t *testing.T) {
	t.Parallel()

	err := MatchExpectedJSON(map[string]any{}, map[string]any{}, MatchMode("subset"))
	require.Error(t, err)
	require.Contains(t, err.Error(), `unsupported match mode "subset"`)
}

// TestNormalizeJSONValue_Lossless verifies lexical equality and preservation of Go integer precision.
func TestNormalizeJSONValue_Lossless(t *testing.T) {
	t.Parallel()
	// Arrange
	want := map[string]any{"id": JSONNumber("9007199254740993")}

	// Act
	got, err := NormalizeJSONValue(map[string]int64{"id": 9007199254740993})

	// Assert
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.NoError(t, MatchExpectedJSON(want, map[string]int64{"id": 9007199254740993}, MatchModeExact))
	require.Error(t, MatchExpectedJSON(1, JSONNumber("1.0"), MatchModePartial))
}

// TestNormalizeJSONValueTags verifies numeric zero, omission, and nil collection semantics.
func TestNormalizeJSONValueTags(t *testing.T) {
	t.Parallel()
	// Arrange
	input := struct {
		Zero     int            `json:"zero"`
		Omitted  int            `json:"omitted,omitzero"`
		Bool     bool           `json:"bool"`
		Optional *int           `json:"optional,omitzero"`
		Nil      []int          `json:"nil"`
		Empty    []int          `json:"empty"`
		EmptyMap map[string]int `json:"empty_map"`
		Raw      jsontext.Value `json:"raw"`
	}{Zero: 0, Omitted: 0, Bool: false, Optional: nil, Nil: nil, Empty: []int{}, EmptyMap: map[string]int{},
		Raw: jsontext.Value(`{"n":18446744073709551615}`)}

	// Act
	projection, err := NormalizeJSONValue(input)

	// Assert
	require.NoError(t, err)
	require.Equal(t, map[string]any{"zero": JSONNumber("0"), "bool": false, "nil": nil, "empty": []any{},
		"empty_map": map[string]any{}, "raw": map[string]any{"n": JSONNumber("18446744073709551615")}}, projection)
}

// TestJSONNumberToken checks numeric token round-tripping and rejects invalid lexemes.
func TestJSONNumberToken(t *testing.T) {
	t.Parallel()
	// Arrange
	var number JSONNumber

	// Act
	err := json.Unmarshal([]byte(`9007199254740993.00`), &number)
	encoded, marshalErr := json.Marshal(number)
	_, invalidErr := json.Marshal(JSONNumber(" 1"))

	// Assert
	require.NoError(t, err)
	require.NoError(t, marshalErr)
	require.Equal(t, JSONNumber("9007199254740993.00"), number)
	require.Equal(t, `9007199254740993.00`, string(encoded))
	require.Error(t, invalidErr)
	require.Error(t, json.Unmarshal([]byte(`"1"`), &number))
	require.NoError(t, MatchExpectedJSON(JSONNumber("1"), float64(1), MatchModeExact))
}

// TestExpandedMatchers exercises matching, literal dollar fields, and invalid candidates.
func TestExpandedMatchers(t *testing.T) {
	t.Parallel()
	// Arrange
	cases := []struct {
		name, want, got string
		valid           bool
	}{
		{name: "substring", want: `{"$contains":"[literal]"}`, got: `"a[literal]b"`, valid: true},
		{name: "not contains", want: `{"$not_contains":["a","b"]}`, got: `"c"`, valid: true},
		{name: "not contains only accepts strings", want: `{"$not_contains":"a"}`, got: `[]`, valid: false},
		{name: "augmenting path", want: `{"$unordered":[{"$contains":"r"},"red","red"]}`, got: `["red","rose","red"]`, valid: true},
		{name: "distinct duplicates", want: `{"$contains_items":[1,1]}`, got: `[1,2,3]`, valid: false},
		{name: "subset items", want: `{"$contains_items":[1,1]}`, got: `[1,2,1]`, valid: true},
		{name: "invalid nested regex", want: `{"$contains_items":[{"x":{"$matches":"["}}]}`, got: `[{}, {"x":"ok"}]`, valid: false},
		{name: "embedded json", want: `{"$json":{"$unordered":[1,2]}}`, got: `"[2,1]"`, valid: true},
		{name: "embedded trailing data", want: `{"$json":1}`, got: `"1 2"`, valid: false},
		{name: "extended JSON", want: `[{"$date":"x"},{"$oid":"y"}]`, got: `[{"$date":"x"},{"$oid":"y"}]`, valid: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Act
			err := MatchExpectedJSON(mustDecodeExpectedJSON(t, tc.want), mustDecodeExpectedJSON(t, tc.got), MatchModeExact)

			// Assert
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				if tc.name == "invalid nested regex" {
					require.ErrorContains(t, err, "invalid $matches matcher")
				}
			}
		})
	}
}

// TestMatchExpectedJSON_NestedUnorderedDuplicates requires distinct matches even in nested arrays.
func TestMatchExpectedJSON_NestedUnorderedDuplicates(t *testing.T) {
	t.Parallel()
	// Arrange
	want := mustDecodeExpectedJSON(t, `{"$unordered":[{"$unordered":[1,1]},{"$unordered":[1,1]}]}`)
	for _, mode := range []MatchMode{MatchModeExact, MatchModePartial} {
		t.Run(string(mode), func(t *testing.T) {
			t.Parallel()
			// Act
			allMatch := MatchExpectedJSON(want, mustDecodeExpectedJSON(t, `[[1,1],[1,1]]`), mode)
			oneMatches := MatchExpectedJSON(want, mustDecodeExpectedJSON(t, `[[1,1],[1,2]]`), mode)

			// Assert
			require.NoError(t, allMatch)
			require.Error(t, oneMatches)
		})
	}
}

// TestMatchExpectedJSON_PartialDiagnostics distinguishes scalar and array types in a mismatch.
func TestMatchExpectedJSON_PartialDiagnostics(t *testing.T) {
	t.Parallel()
	// Arrange
	number := mustDecodeExpectedJSON(t, `1`)
	empty := mustDecodeExpectedJSON(t, `[]`)

	// Act
	scalarErr := MatchExpectedJSON(number, "1", MatchModePartial)
	arrayErr := MatchExpectedJSON(empty, nil, MatchModePartial)

	// Assert
	require.ErrorContains(t, scalarErr, `expected 1, got "1"`)
	require.ErrorContains(t, arrayErr, "type mismatch: expected array")
	require.NotContains(t, arrayErr.Error(), "length mismatch")
}

// TestValidateExpectedJSON verifies matcher validation without running a comparison.
func TestValidateExpectedJSON(t *testing.T) {
	t.Parallel()
	// Arrange
	validPartial := mustDecodeExpectedJSON(t, `{"status":200,"body":{"$matches":"^ok$"},"extra":{"$present":true}}`)
	invalidRegex := mustDecodeExpectedJSON(t, `{"body":{"$matches":"["}}`)
	invalidPlacement := mustDecodeExpectedJSON(t, `{"$present":true}`)

	// Act
	validErr := ValidateExpectedJSON(validPartial, MatchModePartial)
	regexErr := ValidateExpectedJSON(invalidRegex, MatchModePartial)
	placementErr := ValidateExpectedJSON(invalidPlacement, MatchModeExact)
	modeErr := ValidateExpectedJSON(validPartial, MatchMode("unknown"))

	// Assert
	require.NoError(t, validErr)
	require.ErrorContains(t, regexErr, "invalid $matches matcher")
	require.Error(t, placementErr)
	require.ErrorContains(t, modeErr, "unsupported match mode")
}

// mustDecodeExpectedJSON decodes JSON templates for matcher API tests.
func mustDecodeExpectedJSON(t *testing.T, raw string) any {
	t.Helper()

	decoded, err := DecodeExpectedJSON(jsontext.Value(raw))
	require.NoError(t, err)
	return decoded
}
