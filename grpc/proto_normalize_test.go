package grpc

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/apipb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/typepb"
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
	expected, err := itestkit.DecodeExpectedJSON(jsontext.Value(`"expected"`))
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

// TestNormalizeProtoMessageWithOptions checks caller options, default names and 64-bit JSON strings.
func TestNormalizeProtoMessageWithOptions(t *testing.T) {
	t.Parallel()

	// Arrange.
	// Omitted MarshalOptions fields retain their documented protobuf defaults.
	opts := protojson.MarshalOptions{EmitUnpopulated: true, UseEnumNumbers: true} //nolint:exhaustruct_v5 // Defaults.
	method := &apipb.Method{}                                                     // Unset fields are significant in this scenario.
	method.RequestTypeUrl = "request"
	method.Syntax = typepb.Syntax_SYNTAX_PROTO3
	integer := &descriptorpb.UninterpretedOption{}
	integer.NegativeIntValue = new(int64(-9007199254740993))

	// Act.
	withOpts, err := NormalizeProtoMessageWithOptions(method, opts)
	require.NoError(t, err)
	defaults, err := NormalizeProtoMessage(method)
	require.NoError(t, err)
	large, err := NormalizeProtoMessageWithOptions(integer, protojson.MarshalOptions{})
	require.NoError(t, err)

	// Assert.
	require.Equal(t, map[string]any{
		"edition": "", "name": "", "requestTypeUrl": "request", "requestStreaming": false,
		"responseTypeUrl": "", "responseStreaming": false, "options": []any{},
		"syntax": itestkit.JSONNumber("1"),
	}, withOpts)
	require.Equal(t, map[string]any{"request_type_url": "request", "syntax": "SYNTAX_PROTO3"}, defaults)
	require.Equal(t, map[string]any{"negativeIntValue": "-9007199254740993"}, large)
}
