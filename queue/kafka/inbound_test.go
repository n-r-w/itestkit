package kafka

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"testing"

	"github.com/n-r-w/itestkit/v2/queue/itest"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// TestHarness_PublishBatch checks acknowledged positions in request order and fail-fast behavior.
func TestHarness_PublishBatch(t *testing.T) {
	t.Parallel()

	for _, fail := range []bool{false, true} {
		name := "success"
		if fail {
			name = "partial failure"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			writer := NewMockmessageWriter(gomock.NewController(t))
			harness := newTestHarness(nil, "case-a", writer, nil, func(_ context.Context, _ string) error {
				return nil
			}, nil)
			first, second, third := "first", "", "third"
			requests := []itest.PublishRequest{
				{Topic: "in", Key: nil, Headers: nil, Payload: nil, RawPayload: &first},
				{Topic: "in", Key: nil, Headers: nil, Payload: nil, RawPayload: &second},
				{Topic: "in", Key: nil, Headers: nil, Payload: nil, RawPayload: &third},
			}
			physical := harness.ResolveTopic("in")
			firstCall := writer.EXPECT().SendMessage(gomock.Any(), harnessMessage{
				Topic: physical, Key: nil, Value: []byte(first), Headers: nil, Offset: 0,
			}).Return(int32(0), int64(11), nil)
			secondCall := writer.EXPECT().SendMessage(gomock.Any(), harnessMessage{
				Topic: physical, Key: nil, Value: []byte(second), Headers: nil, Offset: 0,
			}).After(firstCall)
			brokerErr := errors.New("publish failed")
			if fail {
				secondCall.Return(int32(0), int64(0), brokerErr)
			} else {
				secondCall.Return(int32(0), int64(12), nil)
				writer.EXPECT().SendMessage(gomock.Any(), harnessMessage{
					Topic: physical, Key: nil, Value: []byte(third), Headers: nil, Offset: 0,
				}).After(secondCall).Return(int32(0), int64(13), nil)
			}

			// Act
			results, err := harness.PublishBatch(t.Context(), requests)

			// Assert
			if fail {
				require.ErrorIs(t, err, brokerErr)
				require.Nil(t, results)
				return
			}
			require.NoError(t, err)
			require.Len(t, results, 3)
			for idx, offset := range []int64{11, 12, 13} {
				require.Equal(t, itest.PublishResult{
					Topic: "in", Partition: new(int32(0)), Offset: &offset,
					Metadata: map[string]any{"physical_topic": physical},
				}, results[idx])
			}
		})
	}
}

// TestHarness_EnsureTopics checks that provisioning uses the same isolated physical names as ResolveTopic.
func TestHarness_EnsureTopics(t *testing.T) {
	t.Parallel()

	// Arrange
	var provisioned []string
	ensure := func(_ context.Context, topic string) error {
		provisioned = append(provisioned, topic)
		return nil
	}
	left := newTestHarness(nil, newCaseNamespace("Case A/B"), nil, nil, ensure, nil)
	right := newTestHarness(nil, newCaseNamespace("Case A B"), nil, nil, ensure, nil)
	const inbound, outbound = "inbound", "outbound"

	// Act
	leftTopics, err := left.EnsureTopics(t.Context(), inbound, outbound)
	require.NoError(t, err)
	rightTopics, err := right.EnsureTopics(t.Context(), inbound)

	// Assert
	require.NoError(t, err)
	require.Equal(t, map[string]string{inbound: left.ResolveTopic(inbound), outbound: left.ResolveTopic(outbound)}, leftTopics)
	require.Equal(t, map[string]string{inbound: right.ResolveTopic(inbound)}, rightTopics)
	require.Equal(t, []string{leftTopics[inbound], leftTopics[outbound], rightTopics[inbound]}, provisioned)
	require.NotEqual(t, leftTopics[inbound], rightTopics[inbound])
}

// TestHarness_PublishMessageRejectsAmbiguousPayload checks that validation stops before provisioning or writing.
func TestHarness_PublishMessageRejectsAmbiguousPayload(t *testing.T) {
	t.Parallel()

	// Arrange
	writer := NewMockmessageWriter(gomock.NewController(t))
	harness := newTestHarness(nil, "", writer, nil, func(_ context.Context, topic string) error {
		t.Fatalf("unexpected topic provisioning: %s", topic)
		return nil
	}, nil)
	request := itest.PublishRequest{
		Topic: "in", Key: nil, Headers: nil, Payload: jsontext.Value(`null`), RawPayload: new("raw"),
	}

	// Act
	_, err := harness.PublishMessage(t.Context(), request)

	// Assert
	require.ErrorContains(t, err, "mutually exclusive")
}
