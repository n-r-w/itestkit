// Package protojsonview converts protobuf messages into JSON-like values.
package protojsonview

import (
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/n-r-w/itestkit/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// NormalizeMessage projects protobuf JSON using proto field names.
func NormalizeMessage(msg proto.Message) (any, error) {
	return NormalizeMessageWithOptions(msg, defaultOptions())
}

// NormalizeMessageWithOptions projects protobuf JSON using caller-supplied settings.
func NormalizeMessageWithOptions(msg proto.Message, opts protojson.MarshalOptions) (any, error) {
	if msg == nil {
		return nil, errors.New("normalize proto message: nil message")
	}
	raw, err := opts.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("normalize proto message: %w", err)
	}
	return itestkit.DecodeExpectedJSON(raw)
}

// NormalizeValue uses JSON v2 for traversal, tag semantics, and Go container cycle detection.
func NormalizeValue(value any) (any, error) {
	// JSON v2 writes nil pointers as null without calling the registered marshaler.
	marshalers := json.WithMarshalers(json.MarshalFunc(defaultOptions().Marshal))
	raw, err := json.Marshal(value, marshalers,
		json.Deterministic(true), json.FormatNilMapAsNull(true), json.FormatNilSliceAsNull(true))
	if err != nil {
		return nil, fmt.Errorf("normalize value: %w", err)
	}
	return itestkit.DecodeExpectedJSON(raw)
}

// defaultOptions preserves proto field names in fixture comparisons and templates.
func defaultOptions() protojson.MarshalOptions {
	var opts protojson.MarshalOptions
	opts.UseProtoNames = true
	return opts
}
