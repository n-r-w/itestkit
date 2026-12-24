package kafka

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/n-r-w/itestkit/v2/queue/itest"
	"github.com/n-r-w/itestkit/v2/queue/probe"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// newTestHarness creates a harness for tests with explicit initialization of all fields.
func newTestHarness(
	brokers []string,
	caseNamespace string,
	writer messageWriter,
	reader messageReader,
	ensureTopicFn func(context.Context, string) error,
	newReaderFn func(string) (messageReader, error),
) *Harness {
	return &Harness{
		brokers:       brokers,
		caseNamespace: caseNamespace,
		writer:        writer,
		reader:        reader,
		ensureTopicFn: ensureTopicFn,
		newReaderFn:   newReaderFn,
		mu:            sync.Mutex{},
		plan:          nil,
		observed:      nil,
	}
}

// TestHarness_ResolveTopic checks the namespace isolation of topic names.
func TestHarness_ResolveTopic(t *testing.T) {
	t.Parallel()

	// Arrange
	harness := newTestHarness(nil, "case-a", nil, nil, nil, nil)
	harnessWithoutNamespace := newTestHarness(nil, "", nil, nil, nil, nil)

	// Act
	isolated := harness.ResolveTopic("orders")
	unscoped := harnessWithoutNamespace.ResolveTopic("orders")

	// Assert
	require.Equal(t, "case-a.orders", isolated)
	require.Equal(t, "orders", unscoped)
}

// TestNormalizeNamespace checks case namespace normalization for a safe topic-prefix.
func TestNormalizeNamespace(t *testing.T) {
	t.Parallel()

	require.Empty(t, normalizeNamespace("   "))
	require.Equal(t, "case-a-orders", normalizeNamespace("Case A / Orders"))
	require.Equal(t, "suite-case-1", normalizeNamespace("suite__case#1"))
}

// TestHarness_PublishAndVerifyFlow checks publication metadata and verification of the same record.
func TestHarness_PublishAndVerifyFlow(t *testing.T) {
	t.Parallel()

	// Arrange
	ctrl := gomock.NewController(t)
	writer := NewMockmessageWriter(ctrl)
	reader := NewMockmessageReader(ctrl)

	key := ""
	payload := jsontext.Value(`{"event":"created","order_id":9007199254740993}`)
	physical := "case-a.orders"
	record := harnessMessage{
		Topic: physical, Key: []byte{}, Value: payload,
		Headers: []harnessHeader{{Key: "x-flow", Value: []byte("itest")}}, Offset: 0,
	}
	writer.EXPECT().SendMessage(gomock.Any(), record).Return(int32(2), int64(1), nil)

	observed := record
	observed.Offset = 1
	readerMessages := []harnessMessage{observed}
	reader.EXPECT().FetchMessage(gomock.Any()).AnyTimes().DoAndReturn(
		func(_ context.Context) (harnessMessage, error) {
			if len(readerMessages) == 0 {
				return deadlineExceededMessage(), context.DeadlineExceeded
			}

			message := readerMessages[0]
			readerMessages = readerMessages[1:]
			return message, nil
		},
	)

	harness := newTestHarness(
		[]string{"127.0.0.1:9092"},
		"case-a",
		writer,
		nil,
		func(_ context.Context, _ string) error { return nil },
		func(_ string) (messageReader, error) { return reader, nil },
	)

	// Act
	err := harness.PlanOutbound(t.Context(), probe.OutboundExpectation{
		Topic:         "orders",
		Key:           &key,
		Headers:       map[string]string{"x-flow": "itest"},
		HeadersMode:   probe.HeadersModeExact,
		ExpectedCount: 1,
		Payload:       payload,
		PayloadSubset: nil,
		Ordering:      probe.OrderingStrict,
	})
	require.NoError(t, err)
	published, err := harness.PublishMessage(t.Context(), itest.PublishRequest{
		Topic: "orders", Key: &key, Headers: map[string]string{"x-flow": "itest"}, Payload: payload, RawPayload: nil,
	})
	require.NoError(t, err)
	result, err := harness.VerifyOutbound(t.Context())

	// Assert
	require.NoError(t, err)
	require.Equal(t, itest.PublishResult{
		Topic: "orders", Partition: new(int32(2)), Offset: new(int64(1)),
		Metadata: map[string]any{"physical_topic": physical},
	}, published)
	require.Equal(t, 1, result.MatchedCount)
	require.Len(t, result.ObservedMessages, 1)
	require.Equal(t, "orders", result.ObservedMessages[0].Topic)
}

// TestHarness_AwaitZeroExpectedCountWindow checks await semantics when expected_count=0.
func TestHarness_AwaitZeroExpectedCountWindow(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	writer := NewMockmessageWriter(ctrl)
	reader := NewMockmessageReader(ctrl)
	reader.EXPECT().FetchMessage(gomock.Any()).AnyTimes().Return(deadlineExceededMessage(), context.DeadlineExceeded)

	harness := newTestHarness(
		[]string{"127.0.0.1:9092"},
		"case-a",
		writer,
		nil,
		func(_ context.Context, _ string) error { return nil },
		func(_ string) (messageReader, error) { return reader, nil },
	)

	err := harness.PlanOutbound(t.Context(), probe.OutboundExpectation{
		Topic:         "orders",
		Key:           nil,
		Headers:       nil,
		HeadersMode:   "",
		ExpectedCount: 0,
		Payload:       nil,
		PayloadSubset: nil,
		Ordering:      "",
	})
	require.NoError(t, err)

	_, awaitErr := harness.AwaitOutbound(t.Context())
	require.Error(t, awaitErr)
	require.Contains(t, awaitErr.Error(), "retry window is still open")

	expiredCtx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()

	result, awaitErr := harness.AwaitOutbound(expiredCtx)
	require.NoError(t, awaitErr)
	require.Equal(t, 0, result.MatchedCount)
}

// TestHarness_CleanupBroker checks the release of reader/writer resources.
func TestHarness_CleanupBroker(t *testing.T) {
	t.Parallel()
	// Arrange
	ctrl := gomock.NewController(t)
	writer := NewMockmessageWriter(ctrl)
	reader := NewMockmessageReader(ctrl)
	readerErr := errors.New("reader failed to close")
	writerErr := errors.New("writer failed to close")
	writer.EXPECT().Close().Return(writerErr)
	reader.EXPECT().Close().Return(readerErr)
	harness := newTestHarness(nil, "", writer, reader, nil, nil)

	// Act
	err := harness.CleanupBroker(t.Context())
	secondErr := harness.CleanupBroker(t.Context())
	_, publishErr := harness.PublishMessage(t.Context(), itest.PublishRequest{
		Topic: "orders", Key: nil, Headers: nil, Payload: jsontext.Value(`null`), RawPayload: nil,
	})

	// Assert
	require.ErrorIs(t, err, readerErr)
	require.ErrorIs(t, err, writerErr)
	require.NoError(t, secondErr)
	require.ErrorIs(t, publishErr, errBrokerClosed)
}

// TestHarness_RequirePlanErrors checks for errors when calling await/verify without PlanOutbound.
func TestHarness_RequirePlanErrors(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	writer := NewMockmessageWriter(ctrl)
	reader := NewMockmessageReader(ctrl)
	reader.EXPECT().FetchMessage(gomock.Any()).AnyTimes().Return(deadlineExceededMessage(), context.DeadlineExceeded)

	harness := newTestHarness(nil, "", writer, reader, nil, nil)

	_, awaitErr := harness.AwaitOutbound(t.Context())
	require.Error(t, awaitErr)
	require.Contains(t, awaitErr.Error(), "outbound plan is not initialized")
	_, verifyErr := harness.VerifyOutbound(t.Context())
	require.Error(t, verifyErr)
	require.Contains(t, verifyErr.Error(), "outbound plan is not initialized")
}

// deadlineExceededMessage returns an empty kafka message for "no new data" scenarios.
func deadlineExceededMessage() harnessMessage {
	return harnessMessage{
		Topic:   "",
		Key:     nil,
		Value:   nil,
		Headers: nil,
		Offset:  0,
	}
}
