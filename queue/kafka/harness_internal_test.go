package kafka

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/IBM/sarama"
	"github.com/stretchr/testify/require"
)

// TestRunWithContext_PropagatesOperationResult verifies that an operation error is returned without mangling.
func TestRunWithContext_PropagatesOperationResult(t *testing.T) {
	t.Parallel()

	expectedErr := errors.New("operation failed")
	err := runWithContext(t.Context(), func() error {
		return expectedErr
	})
	require.ErrorIs(t, err, expectedErr)
}

// TestRunWithContext_CanceledBeforeOperation checks the priority of canceling a context when the ctx has already been canceled.
func TestRunWithContext_CanceledBeforeOperation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	releaseCh := make(chan struct{})

	err := runWithContext(ctx, func() error {
		<-releaseCh
		return nil
	})
	require.ErrorIs(t, err, context.Canceled)
	close(releaseCh)
}

// TestRunWithContext_CanceledDuringOperation checks for early exit when a context is canceled during a blocking operation.
func TestRunWithContext_CanceledDuringOperation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	startedCh := make(chan struct{})
	releaseCh := make(chan struct{})
	errCh := make(chan error, 1)

	go func() {
		errCh <- runWithContext(ctx, func() error {
			close(startedCh)
			<-releaseCh
			return nil
		})
	}()

	select {
	case <-startedCh:
	case <-time.After(time.Second):
		t.Fatal("operation did not start in time")
	}

	cancel()
	select {
	case err := <-errCh:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("runWithContext did not exit after context cancellation")
	}
	close(releaseCh)
}

// TestIsTopicAlreadyExistsError tests the error detection of an existing topic.
func TestIsTopicAlreadyExistsError(t *testing.T) {
	t.Parallel()

	require.False(t, isTopicAlreadyExistsError(nil))
	require.True(t, isTopicAlreadyExistsError(sarama.ErrTopicAlreadyExists))
	require.True(t, isTopicAlreadyExistsError(errors.New("topic ALREADY EXISTS")))
	require.False(t, isTopicAlreadyExistsError(errors.New("unknown error")))
}

// TestCaseNamespaceAcrossProcesses verifies that first allocations in independent binaries do not share a topic.
func TestCaseNamespaceAcrossProcesses(t *testing.T) {
	t.Parallel()

	// Arrange.
	const childEnv = "ITESTKIT_TEST_TOPIC_CHILD"
	if os.Getenv(childEnv) == "1" {
		harness := newTestHarness(nil, newCaseNamespace("Case A/B"), nil, nil, nil, nil)
		_, err := fmt.Fprintln(os.Stdout, harness.ResolveTopic("orders"))
		require.NoError(t, err)
		return
	}
	binary, err := os.Executable()
	require.NoError(t, err)

	// Act.
	var topics [2]string
	for index := range topics {
		cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestCaseNamespaceAcrossProcesses$")
		cmd.Env = append(os.Environ(), childEnv+"=1")
		output, runErr := cmd.CombinedOutput()
		require.NoError(t, runErr, "%s", output)
		topics[index], _, _ = strings.Cut(string(output), "\n")
	}

	// Assert.
	for _, topic := range topics {
		require.Regexp(t, `^case-a-b-[a-z0-9-]+\.orders$`, topic)
	}
	require.NotEqual(t, topics[0], topics[1])
}

// TestToSaramaRecordHeaders_EmptyValue verifies an empty fixture string stays non-null on the Kafka record.
func TestToSaramaRecordHeaders_EmptyValue(t *testing.T) {
	t.Parallel()

	// Arrange.
	headers := mapToKafkaHeaders(map[string]string{"empty": ""})

	// Act.
	result := toSaramaRecordHeaders(headers)

	// Assert.
	require.Len(t, result, 1)
	require.Equal(t, []byte("empty"), result[0].Key)
	require.NotNil(t, result[0].Value)
	require.Empty(t, result[0].Value)
}
