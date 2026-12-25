package grpc

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/emptypb"
)

// TestDecodeProtoJSON_NilMessage checks that decoding requires a message destination.
func TestDecodeProtoJSON_NilMessage(t *testing.T) {
	t.Parallel()

	err := DecodeProtoJSON(jsontext.Value(`{}`), nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil message")
}

// TestErrorInspector_FromError_ContextErrors checks direct and wrapped context failures.
func TestErrorInspector_FromError_ContextErrors(t *testing.T) {
	t.Parallel()

	// Arrange.
	inspector := ErrorInspector{}

	// Act and assert.
	code, msg, ok := inspector.FromError(context.Canceled)
	require.True(t, ok)
	require.Equal(t, codes.Canceled.String(), code)
	require.Equal(t, context.Canceled.Error(), msg)

	code, msg, ok = inspector.FromError(fmt.Errorf("wrapped: %w", context.DeadlineExceeded))
	require.True(t, ok)
	require.Equal(t, codes.DeadlineExceeded.String(), code)
	require.Equal(t, "wrapped: "+context.DeadlineExceeded.Error(), msg)
}

// TestNormalizeProtoMessage_EmptyObjectIsStable ensures empty messages project to an empty object.
func TestNormalizeProtoMessage_EmptyObjectIsStable(t *testing.T) {
	t.Parallel()

	normalized, err := NormalizeProtoMessage(&emptypb.Empty{})
	require.NoError(t, err)
	require.Equal(t, map[string]any{}, normalized)
}
