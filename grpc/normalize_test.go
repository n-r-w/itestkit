package grpc

import (
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/apipb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// TestNormalizeValue_Composite verifies JSON tags, omissions, nested protobufs, and lossless numbers.
func TestNormalizeValue_Composite(t *testing.T) {
	t.Parallel()

	// Arrange.
	type embedded struct {
		Count uint64 `json:"count,string"`
	}
	value := struct {
		embedded
		Field        *apipb.Method          `json:"method"`
		Entries      []any                  `json:"items"`
		Ignored      func()                 `json:"-"`
		NilConcrete  *wrapperspb.Int64Value `json:"nil_concrete"`
		NilInterface proto.Message          `json:"nil_interface"`
		OmitEmpty    any                    `json:"empty,omitempty"`
		OmitZero     int                    `json:"zero,omitzero"`
		KeepZero     int                    `json:"keep_zero,omitempty"`
	}{
		embedded:     embedded{Count: 9007199254740993},
		Field:        &apipb.Method{}, // Check proto defaults, not the generated Go struct.
		Entries:      []any{map[int]proto.Message{7: wrapperspb.Int64(9007199254740993)}, uint64(9007199254740993)},
		Ignored:      func() {},
		NilConcrete:  nil,
		NilInterface: (*dynamicpb.Message)(nil),
		OmitEmpty:    wrapperspb.String(""),
		OmitZero:     0,
		KeepZero:     0,
	}

	// Act.
	got, err := NormalizeValue(value)

	// Assert.
	require.NoError(t, err)
	require.Equal(t, map[string]any{
		"count":         "9007199254740993",
		"method":        map[string]any{},
		"items":         []any{map[string]any{"7": "9007199254740993"}, itestkit.JSONNumber("9007199254740993")},
		"nil_concrete":  nil,
		"nil_interface": nil,
		"keep_zero":     itestkit.JSONNumber("0"),
	}, got)
}

// TestNormalizeValue_Cycles rejects cyclic Go and protobuf values but accepts shared leaves.
func TestNormalizeValue_Cycles(t *testing.T) {
	t.Parallel()

	// Arrange.
	type node struct {
		Message proto.Message `json:"message"`
		Next    *node         `json:"next"`
	}
	head := &node{Message: wrapperspb.String("head"), Next: nil}
	head.Next = head
	object := map[string]any{}
	object["self"] = object
	items := []any{nil}
	items[0] = items
	protoObject := &structpb.Struct{}
	protoObject.Fields = map[string]*structpb.Value{"self": structpb.NewStructValue(protoObject)}
	protoList := &structpb.ListValue{}
	protoList.Values = []*structpb.Value{structpb.NewListValue(protoList)}
	shared := wrapperspb.Int64(1)
	sharedProtoLeaf := structpb.NewStringValue("leaf")
	sharedProtoList := &structpb.ListValue{Values: []*structpb.Value{sharedProtoLeaf, sharedProtoLeaf}}

	// Act and assert.
	for _, value := range []any{head, object, items, []any{protoObject}, []any{protoList}} {
		_, err := NormalizeValue(value)
		require.ErrorContains(t, err, "cycle")
	}
	got, err := NormalizeValue([]proto.Message{shared, shared})
	require.NoError(t, err)
	require.Equal(t, []any{"1", "1"}, got)
	got, err = NormalizeValue([]any{sharedProtoList})
	require.NoError(t, err)
	require.Equal(t, []any{[]any{"leaf", "leaf"}}, got)
}
