package itestkit

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
)

// DecodeStrictJSON decodes one JSON value, rejects unknown struct fields, and preserves untyped numbers.
func DecodeStrictJSON(raw jsontext.Value, target any) error {
	if err := json.Unmarshal(raw, target, json.RejectUnknownMembers(true),
		json.WithUnmarshalers(json.UnmarshalFromFunc(decodeUntypedJSON))); err != nil {
		return fmt.Errorf("decode json: %w", err)
	}
	return nil
}

// decodeUntypedJSON preserves number lexemes when no concrete Go type has been supplied.
func decodeUntypedJSON(dec *jsontext.Decoder, target *any) error {
	if *target != nil {
		return errors.ErrUnsupported // Preserve v2 decoding into the existing concrete type.
	}
	value, err := readJSONNode(dec)
	if err != nil {
		return err
	}
	*target = value
	return nil
}
