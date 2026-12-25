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

// TestDecodeStrictJSON_UntypedNumbers preserves lexemes in a root any and untyped struct fields.
func TestDecodeStrictJSON_UntypedNumbers(t *testing.T) {
	t.Parallel()
	// Arrange
	var scalar any
	var payload struct {
		ID   int64 `json:"id"`
		Data any   `json:"data"`
	}

	// Act
	scalarErr := DecodeStrictJSON(jsontext.Value(`9007199254740993`), &scalar)
	payloadErr := DecodeStrictJSON(jsontext.Value(`{"id":9007199254740993,"data":{"value":[1.00]}}`), &payload)

	// Assert
	require.NoError(t, scalarErr)
	require.Equal(t, JSONNumber("9007199254740993"), scalar)
	require.NoError(t, payloadErr)
	require.Equal(t, int64(9007199254740993), payload.ID)
	require.Equal(t, map[string]any{"value": []any{JSONNumber("1.00")}}, payload.Data)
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
