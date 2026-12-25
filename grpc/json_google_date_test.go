//nolint:exhaustruct_v5 // dynamic protobuf descriptor fixtures in this file initialize only fields relevant to the tested decode behavior.
package grpc

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

// TestDecodeProtoJSONWithGoogleDateStrings_ConvertsDateString checks date conversion without rounding
// other numeric fields.
func TestDecodeProtoJSONWithGoogleDateStrings_ConvertsDateString(t *testing.T) {
	t.Parallel()

	// Arrange.
	message := dynamicpb.NewMessage(buildGoogleDateFixtureDescriptor(t))

	// Act.
	raw := jsontext.Value(`{"startDate":"2026-03-11","sequence":9007199254740993}`)
	err := DecodeProtoJSONWithGoogleDateStrings(raw, message)

	// Assert.
	require.NoError(t, err)
	startDateField := message.Descriptor().Fields().ByName(protoreflect.Name("start_date"))
	dateMessage := message.Get(startDateField).Message()
	sequenceField := message.Descriptor().Fields().ByName("sequence")

	require.Equal(t, int64(9007199254740993), message.Get(sequenceField).Int())
	require.EqualValues(
		t,
		2026,
		dateMessage.Get(dateMessage.Descriptor().Fields().ByName(protoreflect.Name("year"))).Int(),
	)
	require.EqualValues(
		t,
		3,
		dateMessage.Get(dateMessage.Descriptor().Fields().ByName(protoreflect.Name("month"))).Int(),
	)
	require.EqualValues(
		t,
		11,
		dateMessage.Get(dateMessage.Descriptor().Fields().ByName(protoreflect.Name("day"))).Int(),
	)
}

// TestDecodeProtoJSONWithGoogleDateStrings_InvalidDate checks for an error on an invalid date.
func TestDecodeProtoJSONWithGoogleDateStrings_InvalidDate(t *testing.T) {
	t.Parallel()

	// Arrange.
	message := dynamicpb.NewMessage(buildGoogleDateFixtureDescriptor(t))

	// Act.
	err := DecodeProtoJSONWithGoogleDateStrings(jsontext.Value(`{"start_date":"bad-date"}`), message)

	// Assert.
	require.Error(t, err)
}

// TestDecodeProtoJSONWithGoogleDateStrings_MapValues checks date conversion in direct and nested map values.
func TestDecodeProtoJSONWithGoogleDateStrings_MapValues(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		raw  jsontext.Value
		want string
	}{
		{
			name: "direct date",
			raw:  jsontext.Value(`{"dates":{"checkin":"2026-03-11"}}`),
			want: `{"dates":{"checkin":{"year":2026,"month":3,"day":11}}}`,
		},
		{
			name: "nested date",
			raw:  jsontext.Value(`{"nested":{"booking":{"date":"2026-03-12"}}}`),
			want: `{"nested":{"booking":{"date":{"year":2026,"month":3,"day":12}}}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Arrange.
			message := dynamicpb.NewMessage(buildGoogleDateFixtureDescriptor(t))

			// Act.
			err := DecodeProtoJSONWithGoogleDateStrings(tc.raw, message)

			// Assert.
			require.NoError(t, err)
			decoded, err := protojson.Marshal(message)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(decoded))
		})
	}
}

// TestDecodeProtoJSONWithGoogleDateStrings_InvalidMapValue checks that invalid dates identify their map entry.
func TestDecodeProtoJSONWithGoogleDateStrings_InvalidMapValue(t *testing.T) {
	t.Parallel()

	// Arrange.
	message := dynamicpb.NewMessage(buildGoogleDateFixtureDescriptor(t))

	// Act.
	err := DecodeProtoJSONWithGoogleDateStrings(jsontext.Value(`{"dates":{"checkin":"bad-date"}}`), message)

	// Assert.
	require.ErrorContains(t, err, `normalize field "dates": normalize map entry "checkin": parse google.type.Date`)
}

// buildGoogleDateFixtureDescriptor builds a dynamic message with singular and map-contained date fields.
func buildGoogleDateFixtureDescriptor(t *testing.T) protoreflect.MessageDescriptor {
	t.Helper()

	fileDescriptor, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name:    new("google_type_date_fixture.proto"),
		Package: new("google.type"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: new("Date"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:   new("year"),
						Number: proto.Int32(1),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(),
					},
					{
						Name:   new("month"),
						Number: proto.Int32(2),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(),
					},
					{
						Name:   new("day"),
						Number: proto.Int32(3),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(),
					},
				},
			},
			{
				Name: new("NestedMessage"),
				Field: []*descriptorpb.FieldDescriptorProto{{
					Name:     new("date"),
					Number:   proto.Int32(1),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: new(".google.type.Date"),
				}},
			},
			{
				Name: new("Event"),
				NestedType: []*descriptorpb.DescriptorProto{
					googleDateMapEntry("DatesEntry", ".google.type.Date"),
					googleDateMapEntry("NestedEntry", ".google.type.NestedMessage"),
				},
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     new("start_date"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: new(".google.type.Date"),
						JsonName: new("startDate"),
					},
					{
						Name:   new("label"),
						Number: proto.Int32(2),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
					},
					{
						Name:   new("sequence"),
						Number: proto.Int32(3),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(),
					},
					{
						Name:     new("dates"),
						Number:   proto.Int32(4),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: new(".google.type.Event.DatesEntry"),
					},
					{
						Name:     new("nested"),
						Number:   proto.Int32(5),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: new(".google.type.Event.NestedEntry"),
					},
				},
			},
		},
		Syntax: new("proto3"),
	}, nil)
	require.NoError(t, err)

	messageDescriptor := fileDescriptor.Messages().ByName(protoreflect.Name("Event"))
	require.NotNil(t, messageDescriptor)

	return messageDescriptor
}

// googleDateMapEntry builds the synthetic entry for a string-to-message map field.
func googleDateMapEntry(name, valueType string) *descriptorpb.DescriptorProto {
	return &descriptorpb.DescriptorProto{
		Name:    &name,
		Options: &descriptorpb.MessageOptions{MapEntry: new(true)},
		Field: []*descriptorpb.FieldDescriptorProto{
			{
				Name:   new("key"),
				Number: proto.Int32(1),
				Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
			},
			{
				Name:     new("value"),
				Number:   proto.Int32(2),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
				TypeName: &valueType,
			},
		},
	}
}
