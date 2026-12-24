package itestkit

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// JSONNumber stores an exact JSON numeric token. Equality is lexical.
type JSONNumber string

// MarshalJSONTo emits the number without quoting or rounding.
func (n JSONNumber) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !n.valid() {
		return fmt.Errorf("invalid JSON number %q", n)
	}
	return enc.WriteValue(jsontext.Value(n))
}

// UnmarshalJSONFrom reads one JSON number into owned storage.
func (n *JSONNumber) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	if tok.Kind() != jsontext.KindNumber {
		return fmt.Errorf("expected JSON number, got %v", tok.Kind())
	}
	*n = JSONNumber(tok.String())
	return nil
}

// valid requires one numeric token, without JSON document whitespace.
func (n JSONNumber) valid() bool {
	raw := jsontext.Value(n)
	return strings.TrimSpace(string(n)) == string(n) && raw.Kind() == jsontext.KindNumber && raw.IsValid()
}

// decodeJSONTree parses one complete JSON value using owned numeric lexemes.
func decodeJSONTree(raw jsontext.Value) (any, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	value, err := readJSONNode(dec)
	if err != nil {
		return nil, err
	}
	if _, trailingErr := dec.ReadToken(); !errors.Is(trailingErr, io.EOF) {
		return nil, errors.New("trailing data after JSON value")
	}
	return value, nil
}

// readJSONNode copies scalar tokens before continuing to another read.
func readJSONNode(dec *jsontext.Decoder) (any, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	switch tok.Kind() {
	case jsontext.KindNull:
		return nil, nil //nolint:nilnil // nil represents the JSON null value.
	case 't':
		return true, nil
	case 'f':
		return false, nil
	case '0':
		return JSONNumber(tok.String()), nil
	case '"':
		return tok.String(), nil
	case '[':
		return readJSONArray(dec)
	case '{':
		return readJSONObject(dec)
	case jsontext.KindInvalid, jsontext.KindEndArray, jsontext.KindEndObject:
	}
	return nil, fmt.Errorf("unexpected JSON token %s", tok)
}

// readJSONArray preserves array order and distinguishes empty arrays from null.
func readJSONArray(dec *jsontext.Decoder) ([]any, error) {
	items := make([]any, 0)
	for dec.PeekKind() != ']' {
		item, err := readJSONNode(dec)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	_, err := dec.ReadToken()
	return items, err
}

// readJSONObject reads object names before reading their values.
func readJSONObject(dec *jsontext.Decoder) (map[string]any, error) {
	fields := make(map[string]any)
	for dec.PeekKind() != '}' {
		token, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		key := token.String()
		val, err := readJSONNode(dec)
		if err != nil {
			return nil, err
		}
		fields[key] = val
	}
	_, err := dec.ReadToken()
	return fields, err
}

// NormalizeJSONValue projects a Go value to the lossless JSON tree. It reuses
// canonical trees; callers must not modify shared values during comparison.
func NormalizeJSONValue(value any) (any, error) {
	if isCanonicalJSON(value, 0) {
		return value, nil
	}
	raw, err := json.Marshal(value, json.Deterministic(true),
		json.FormatNilMapAsNull(true), json.FormatNilSliceAsNull(true))
	if err != nil {
		return nil, err
	}
	return DecodeExpectedJSON(raw)
}

// isCanonicalJSON identifies trees that need no serialization. Limit recursion
// here so cyclic Go data is handed to json.Marshal for regular cycle detection.
func isCanonicalJSON(value any, depth int) bool {
	const maxFastPathDepth = 128
	if depth > maxFastPathDepth {
		return false
	}
	switch value := value.(type) {
	case nil, bool:
		return true
	case string:
		return utf8.ValidString(value)
	case JSONNumber:
		return value.valid()
	case []any:
		for _, item := range value {
			if !isCanonicalJSON(item, depth+1) {
				return false
			}
		}
		return value != nil
	case map[string]any:
		for key, item := range value {
			if !utf8.ValidString(key) || !isCanonicalJSON(item, depth+1) {
				return false
			}
		}
		return value != nil
	default:
		return false
	}
}

// cloneJSONTree snapshots an already canonical tree. Scalars are immutable.
func cloneJSONTree(value any) any {
	switch value := value.(type) {
	case map[string]any:
		cloned := make(map[string]any, len(value))
		for key, child := range value {
			cloned[key] = cloneJSONTree(child)
		}
		return cloned
	case []any:
		cloned := make([]any, len(value))
		for i, child := range value {
			cloned[i] = cloneJSONTree(child)
		}
		return cloned
	default:
		return value
	}
}
