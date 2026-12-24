//go:build integration

package kafka

import (
	"context"
	"encoding/json/jsontext"
	"strings"
	"testing"
	"time"

	"github.com/IBM/sarama"
	"github.com/n-r-w/itestkit/v2/queue/itest"
	"github.com/n-r-w/itestkit/v2/queue/probe"
	"github.com/stretchr/testify/require"
)

// newIntegrationHarness picks up the suite and returns a case-level harness with cleanup via t.Cleanup.
func newIntegrationHarness(t *testing.T, namespace string, opts ...SuiteOption) (*Suite, *Harness) {
	t.Helper()

	suite, err := StartSuite(t.Context(), opts...)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, suite.Close(context.Background()))
	})

	harness, err := suite.NewHarness(namespace)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, harness.CleanupBroker(context.Background()))
	})

	return suite, harness
}

// TestIntegrationHarness_PublishAwaitVerify provisions a topic, publishes to it and verifies the recorded message.
//
//nolint:paralleltest // Docker Kafka integration tests run serially.
func TestIntegrationHarness_PublishAwaitVerify(t *testing.T) {
	// Arrange
	const clusterID = "itestkit-kafka-v2"
	suite, harness := newIntegrationHarness(t, "integration/publish verify", WithClusterID(clusterID))
	// The v0.45.0 Kafka module reads CLUSTER_ID from the container environment;
	// its confluent-local startup script still formats storage with a random UUID.
	require.Equal(t, clusterID, suite.container.ClusterID, "container CLUSTER_ID environment value")
	admin, err := sarama.NewClusterAdmin(suite.Brokers(), newSaramaConfig())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close()) })
	const topic = "orders"
	payload := jsontext.Value(`{"event":"created","order_id":9007199254740993}`)
	key := ""
	headers := map[string]string{"x-flow": "itest"}

	// Act: provision before the observer or publisher can create the topic.
	topics, err := harness.EnsureTopics(t.Context(), topic)
	require.NoError(t, err)
	brokerTopics, err := admin.ListTopics()
	require.NoError(t, err)
	require.Contains(t, brokerTopics, topics[topic])
	require.EqualValues(t, 1, brokerTopics[topics[topic]].NumPartitions)
	err = harness.PlanOutbound(t.Context(), probe.OutboundExpectation{
		Topic: topic, Key: &key, Headers: headers, HeadersMode: probe.HeadersModeExact,
		ExpectedCount: 1, Payload: payload, PayloadSubset: nil, Ordering: probe.OrderingStrict,
	})
	require.NoError(t, err)
	published, err := harness.PublishMessage(t.Context(), itest.PublishRequest{
		Topic: topic, Key: &key, Headers: headers, Payload: payload, RawPayload: nil,
	})
	require.NoError(t, err)

	var awaitResult probe.CheckResult
	require.Eventually(t, func() bool {
		attemptCtx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()

		result, awaitErr := harness.AwaitOutbound(attemptCtx)
		if awaitErr != nil {
			return false
		}

		awaitResult = result
		return true
	}, 20*time.Second, 100*time.Millisecond)
	verifyResult, err := harness.VerifyOutbound(t.Context())

	// Assert
	require.NoError(t, err)
	require.Equal(t, 1, awaitResult.MatchedCount)
	require.Equal(t, 1, verifyResult.MatchedCount)
	require.Len(t, verifyResult.ObservedMessages, 1)
	require.Equal(t, probe.Message{
		Topic: topic, Key: &key, Headers: headers, Payload: payload, Offset: 0,
	}, verifyResult.ObservedMessages[0])
	require.Equal(t, itest.PublishResult{
		Topic: topic, Partition: new(int32(0)), Offset: new(verifyResult.ObservedMessages[0].Offset),
		Metadata: map[string]any{"physical_topic": topics[topic]},
	}, published)
}

// TestIntegrationHarness_AwaitZeroCountFailsOnFirstMatch checks the negative scenario expected_count=0.
//
//nolint:paralleltest // Docker Kafka integration tests run serially.
func TestIntegrationHarness_AwaitZeroCountFailsOnFirstMatch(t *testing.T) {
	// Arrange
	_, harness := newIntegrationHarness(t, "integration/zero count")

	err := harness.PlanOutbound(t.Context(), probe.OutboundExpectation{
		Topic:         "orders",
		Key:           nil,
		Headers:       map[string]string{"x-flow": "itest"},
		HeadersMode:   "",
		ExpectedCount: 0,
		Payload:       nil,
		PayloadSubset: nil,
		Ordering:      "",
	})
	require.NoError(t, err)

	// Act
	err = harness.PublishJSON(
		t.Context(),
		"orders",
		nil,
		map[string]string{"x-flow": "itest"},
		map[string]any{"event": "created", "order_id": "order-200"},
	)
	require.NoError(t, err)

	var awaitErr error
	require.Eventually(t, func() bool {
		attemptCtx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()

		_, awaitErr = harness.AwaitOutbound(attemptCtx)
		if awaitErr == nil {
			return false
		}

		return strings.Contains(awaitErr.Error(), "expected_count=0")
	}, 20*time.Second, 100*time.Millisecond)
	// Assert
	require.Error(t, awaitErr)
	require.Contains(t, awaitErr.Error(), "expected_count=0")
}
