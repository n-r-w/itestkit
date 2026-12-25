package jsonsubset

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestMatch_ObjectSubsetAllowsExtraActualFields checks recursive object subset matching.
func TestMatch_ObjectSubsetAllowsExtraActualFields(t *testing.T) {
	t.Parallel()

	actual := map[string]any{
		"meta": map[string]any{
			"source": "api",
			"trace":  "trace-1",
		},
	}
	expected := map[string]any{
		"meta": map[string]any{
			"source": "api",
		},
	}

	mismatchPath, mismatchReason, matched := Match(actual, expected, "$.")

	assert.True(t, matched)
	assert.Empty(t, mismatchPath)
	assert.Empty(t, mismatchReason)
}

// TestMatch_ArraySubsetUsesPositionalPrefix checks array prefix matching.
func TestMatch_ArraySubsetUsesPositionalPrefix(t *testing.T) {
	t.Parallel()

	actual := []any{"first", "second"}
	expected := []any{"first"}

	mismatchPath, mismatchReason, matched := Match(actual, expected, "$")

	assert.True(t, matched)
	assert.Empty(t, mismatchPath)
	assert.Empty(t, mismatchReason)
}

// TestMatch_ReportsMissingObjectKey checks missing-key diagnostics.
func TestMatch_ReportsMissingObjectKey(t *testing.T) {
	t.Parallel()

	mismatchPath, mismatchReason, matched := Match(map[string]any{}, map[string]any{"id": "1"}, "$")

	assert.False(t, matched)
	assert.Equal(t, "$.id", mismatchPath)
	assert.Equal(t, "key is missing", mismatchReason)
}

// TestMatch_ReportsScalarTypes checks that mismatches distinguish strings from JSON scalar tokens.
func TestMatch_ReportsScalarTypes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		actual   string
		expected any
		want     string
	}{
		{name: "number", actual: "1", expected: 1, want: `expected 1, got "1"`},
		{name: "boolean", actual: "true", expected: true, want: `expected true, got "true"`},
		{name: "null", actual: "null", expected: nil, want: `expected null, got "null"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Arrange.
			actual := map[string]any{"field": tc.actual}
			expected := map[string]any{"field": tc.expected}

			// Act.
			mismatchPath, mismatchReason, matched := Match(actual, expected, "$")

			// Assert.
			assert.False(t, matched)
			assert.Equal(t, "$.field", mismatchPath)
			assert.Equal(t, tc.want, mismatchReason)
		})
	}
}
