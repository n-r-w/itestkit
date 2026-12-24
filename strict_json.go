package itestkit

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
)

// DecodeStrictJSON decodes a single JSON value and rejects unknown object members.
func DecodeStrictJSON(raw jsontext.Value, target any) error {
	if err := json.Unmarshal(raw, target, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("decode json: %w", err)
	}
	return nil
}
