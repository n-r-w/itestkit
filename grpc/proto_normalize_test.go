package grpc

import (
	"encoding/json"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// TestNormalizeProtoMessage_NestedValues checks that equivalent nested messages produce the same JSON view.
func TestNormalizeProtoMessage_NestedValues(t *testing.T) {
	t.Parallel()

	// Arrange.
	expected, err := structpb.NewStruct(map[string]any{"response": map[string]any{}})
	require.NoError(t, err)
	actual := &structpb.Struct{Fields: map[string]*structpb.Value{
		"response": structpb.NewStructValue(&structpb.Struct{Fields: nil}),
	}}

	// Act.
	expectedView, err := NormalizeProtoMessage(expected)
	require.NoError(t, err)
	actualView, err := NormalizeProtoMessage(actual)
	require.NoError(t, err)

	// Assert.
	require.Equal(t, expectedView, actualView)
	require.Equal(t, map[string]any{"response": map[string]any{}}, actualView)
}

// TestNormalizeProtoMessage_ScalarJSON checks a wrapper's JSON shape and mismatch diagnostics.
func TestNormalizeProtoMessage_ScalarJSON(t *testing.T) {
	t.Parallel()

	// Arrange.
	message := wrapperspb.String("actual")
	expected, err := itestkit.DecodeExpectedJSON(json.RawMessage(`"expected"`))
	require.NoError(t, err)

	// Act.
	actual, err := NormalizeProtoMessage(message)
	require.NoError(t, err)
	dump, err := json.Marshal(actual)
	require.NoError(t, err)
	mismatch := itestkit.MatchExpectedJSON(expected, actual, itestkit.MatchModeExact)

	// Assert.
	require.JSONEq(t, `"actual"`, string(dump))
	require.ErrorContains(t, mismatch, `"expected"`)
	require.ErrorContains(t, mismatch, `"actual"`)
}
