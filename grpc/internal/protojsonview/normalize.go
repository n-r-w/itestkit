// Package protojsonview converts protobuf messages into JSON-like values.
package protojsonview

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"

	"github.com/n-r-w/itestkit/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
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

// NormalizeValue uses JSON v2 for Go traversal and guarded protobuf JSON for messages.
func NormalizeValue(value any) (any, error) {
	// JSON v2 writes nil pointers as null without calling the registered marshaler.
	marshalers := json.WithMarshalers(json.MarshalFunc(marshalNestedMessage))
	raw, err := json.Marshal(value, marshalers,
		json.Deterministic(true), json.FormatNilMapAsNull(true), json.FormatNilSliceAsNull(true))
	if err != nil {
		return nil, fmt.Errorf("normalize value: %w", err)
	}
	return itestkit.DecodeExpectedJSON(raw)
}

// marshalNestedMessage checks protobuf edges that JSON v2 cannot see through the marshaler.
func marshalNestedMessage(msg proto.Message) ([]byte, error) {
	if hasMessageCycle(msg.ProtoReflect(), make(map[reflect.Value]struct{})) {
		return nil, errors.New("cycle in protobuf message")
	}
	return defaultOptions().Marshal(msg)
}

// hasMessageCycle checks the active path so a shared child on different branches is legal.
func hasMessageCycle(msg protoreflect.Message, active map[reflect.Value]struct{}) bool {
	if !msg.IsValid() {
		return false
	}

	// Reflection views can be recreated; use the underlying Go message pointer as identity.
	identity := reflect.ValueOf(msg.Interface())
	if _, present := active[identity]; present {
		return true
	}
	active[identity] = struct{}{}
	defer delete(active, identity)

	var cyclic bool
	msg.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		cyclic = hasFieldCycle(field, value, active)
		return !cyclic
	})
	return cyclic
}

// hasFieldCycle follows message-valued edges regardless of field cardinality.
func hasFieldCycle(
	field protoreflect.FieldDescriptor, value protoreflect.Value, active map[reflect.Value]struct{},
) bool {
	switch {
	case field.IsMap():
		if field.MapValue().Message() == nil {
			return false
		}
		var cyclic bool
		value.Map().Range(func(_ protoreflect.MapKey, entry protoreflect.Value) bool {
			cyclic = hasMessageCycle(entry.Message(), active)
			return !cyclic
		})
		return cyclic
	case field.Message() == nil:
		return false
	case field.IsList():
		list := value.List()
		for index := range list.Len() {
			if hasMessageCycle(list.Get(index).Message(), active) {
				return true
			}
		}
		return false
	default:
		return hasMessageCycle(value.Message(), active)
	}
}

// defaultOptions preserves proto field names in fixture comparisons and templates.
func defaultOptions() protojson.MarshalOptions {
	var opts protojson.MarshalOptions
	opts.UseProtoNames = true
	return opts
}
