package grpc

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestStatusCodec_Parse_Unsupported checks for an error when the code is unsupported.
func TestStatusCodec_Parse_Unsupported(t *testing.T) {
	t.Parallel()

	// Arrange.
	codec := StatusCodec{}

	// Act and assert.
	for _, raw := range []string{"not_a_code", "CANCELED", " OK", "OK ", "0", ""} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()

			_, err := codec.Parse(raw)
			require.Error(t, err)
		})
	}
}

// TestStatusCodec_Parse_Supported checks canonical gRPC names and the success status.
func TestStatusCodec_Parse_Supported(t *testing.T) {
	t.Parallel()

	// Arrange.
	codec := StatusCodec{}
	names := []string{
		"OK", "Canceled", "Unknown", "InvalidArgument", "DeadlineExceeded", "NotFound",
		"AlreadyExists", "PermissionDenied", "ResourceExhausted", "FailedPrecondition",
		"Aborted", "OutOfRange", "Unimplemented", "Internal", "Unavailable", "DataLoss", "Unauthenticated",
	}

	// Act and assert.
	for _, name := range names {
		got, err := codec.Parse(name)
		require.NoError(t, err)
		require.Equal(t, name, got)
	}
	require.Equal(t, "OK", codec.Success())
	require.ElementsMatch(t, names, SupportedCodeNames())
}

// TestErrorInspector_FromError tests status extraction from a gRPC error.
func TestErrorInspector_FromError(t *testing.T) {
	t.Parallel()

	// Arrange.
	inspector := ErrorInspector{}
	expectedErr := status.Error(codes.NotFound, "missing")

	// Act and assert.
	code, message, ok := inspector.FromError(expectedErr)
	require.True(t, ok)
	require.Equal(t, "NotFound", code)
	require.Equal(t, "missing", message)

	code, message, ok = inspector.FromError(errors.New("boom"))
	require.False(t, ok)
	require.Equal(t, "Unknown", code)
	require.Empty(t, message)
}
