package itestkit

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/require"
)

type strictJSONPayload struct {
	Name string `json:"name"`
}

// TestDecodeStrictJSON_Success tests the underlying successful strict decode.
func TestDecodeStrictJSON_Success(t *testing.T) {
	t.Parallel()

	// Arrange
	payload := strictJSONPayload{Name: ""}
	// Act
	err := DecodeStrictJSON(jsontext.Value(`{"name":"ok"}`), &payload)
	// Assert
	require.NoError(t, err)
	require.Equal(t, strictJSONPayload{Name: "ok"}, payload)
}

// TestDecodeStrictJSON_RejectsUnknownFields checks for rejection on unnecessary fields.
func TestDecodeStrictJSON_RejectsUnknownFields(t *testing.T) {
	t.Parallel()

	// Arrange
	payload := strictJSONPayload{Name: ""}
	// Act
	err := DecodeStrictJSON(jsontext.Value(`{"name":"ok","extra":1}`), &payload)
	// Assert
	require.Error(t, err)
	require.Contains(t, err.Error(), "extra")
}

// TestDecodeStrictJSON_RejectsTrailingData checks for a rejection on trailing JSON.
func TestDecodeStrictJSON_RejectsTrailingData(t *testing.T) {
	t.Parallel()

	// Arrange
	payload := strictJSONPayload{Name: ""}
	// Act
	err := DecodeStrictJSON(jsontext.Value(`{"name":"ok"} {}`), &payload)
	// Assert
	require.Error(t, err)
	require.Contains(t, err.Error(), "after top-level value")
}
