package kafka

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/IBM/sarama"
	"github.com/n-r-w/itestkit/v2/queue/itest"
	"github.com/n-r-w/itestkit/v2/queue/probe"
)

const (
	// pollBatchTimeout bounds the wait for each subsequent observed record.
	pollBatchTimeout = 50 * time.Millisecond
	// saramaNetworkTimeout bounds the Kafka network operations.
	saramaNetworkTimeout = 5 * time.Second
	// namespaceJoiner separates physical namespaces from logical topics and cannot occur in a namespace.
	namespaceJoiner = "."
	// maxKafkaTopicLength is the broker's limit for ASCII topic names.
	maxKafkaTopicLength = 249
)

// errBrokerClosed reports an attempted operation on a cleaned-up harness.
var errBrokerClosed = errors.New("kafka harness is closed")

// PublishMessage describes the message data to be sent to Kafka.
type PublishMessage struct {
	// Topic is the logical destination.
	Topic string
	// Key distinguishes an absent key from an empty key.
	Key *string
	// Headers are record attributes.
	Headers map[string]string
	// Payload contains bytes to send verbatim.
	Payload []byte
}

// Harness implements outbound checks and publishing via Kafka for a single case.
type Harness struct {
	// brokers holds the bootstrap addresses used for admin and reader connections.
	brokers []string
	// caseNamespace holds the readable case prefix and the unique random suffix.
	caseNamespace string

	writer messageWriter
	reader messageReader

	ensureTopicFn func(ctx context.Context, topic string) error
	newReaderFn   func(topic string) (messageReader, error)

	// mu serializes publish, observe and cleanup operations.
	mu sync.Mutex
	// plan is the expectation for the active physical topic.
	plan *probe.OutboundExpectation
	// observed stores records received since the current plan was installed.
	observed []probe.Message
}

var _ itest.InboundHarness = (*Harness)(nil)
var _ itest.OutboundHarness = (*Harness)(nil)

// EnsureTopics provisions topics before consumer startup and maps each trimmed
// logical name to its physical topic. An error does not roll back earlier topics.
func (harness *Harness) EnsureTopics(ctx context.Context, logicalNames ...string) (map[string]string, error) {
	topics := make(map[string]string, len(logicalNames))
	for _, name := range logicalNames {
		logical := strings.TrimSpace(name)
		if _, ok := topics[logical]; ok {
			continue
		}
		physical, err := harness.ensureLogicalTopic(ctx, logical)
		if err != nil {
			return nil, err
		}
		topics[logical] = physical
	}
	return topics, nil
}

// ensureLogicalTopic is the common provisioning path for publish, plan and explicit setup.
func (harness *Harness) ensureLogicalTopic(ctx context.Context, logical string) (string, error) {
	if logical == "" {
		return "", errors.New("topic is required")
	}
	physical, err := harness.composePhysicalTopic(logical)
	if err != nil {
		return "", err
	}
	if err = harness.ensureTopicFn(ctx, physical); err != nil {
		return "", fmt.Errorf("ensure topic %q: %w", physical, err)
	}
	return physical, nil
}

// PublishMessage sends a fixture record and reports its Kafka position. Payload
// and RawPayload are mutually exclusive. If neither is set, the record has a
// null Kafka value. Context cancellation may leave publication indeterminate.
func (harness *Harness) PublishMessage(ctx context.Context, req itest.PublishRequest) (itest.PublishResult, error) {
	if err := req.Validate(); err != nil {
		return itest.PublishResult{}, err
	}
	payload := []byte(req.Payload)
	if req.RawPayload != nil {
		payload = []byte(*req.RawPayload)
	}
	return harness.publish(ctx, PublishMessage{Topic: req.Topic, Key: req.Key, Headers: req.Headers, Payload: payload})
}

// PublishBatch publishes fixture records in input order without retrying failures.
// On failure it returns no results; records already sent are not rolled back.
func (harness *Harness) PublishBatch(ctx context.Context, reqs []itest.PublishRequest) ([]itest.PublishResult, error) {
	results := make([]itest.PublishResult, 0, len(reqs))
	for index, req := range reqs {
		result, err := harness.PublishMessage(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("publish batch record %d: %w", index, err)
		}
		results = append(results, result)
	}
	return results, nil
}

// NewHarness creates an isolated case-level helper for inbound publishing and outbound checks.
func NewHarness(brokers []string, caseNamespace string) (*Harness, error) {
	normalizedBrokers := normalizeBrokers(brokers)
	if len(normalizedBrokers) == 0 {
		return nil, errors.New("kafka brokers are required")
	}

	producer, err := sarama.NewSyncProducer(normalizedBrokers, newSaramaConfig())
	if err != nil {
		return nil, fmt.Errorf("create kafka producer: %w", err)
	}

	harness := &Harness{
		brokers:       normalizedBrokers,
		caseNamespace: newCaseNamespace(caseNamespace),
		writer:        newSaramaWriter(producer),
		reader:        nil,
		ensureTopicFn: nil,
		newReaderFn:   nil,
		mu:            sync.Mutex{},
		plan:          nil,
		observed:      nil,
	}
	harness.ensureTopicFn = func(ctx context.Context, topic string) error {
		return ensureTopic(ctx, harness.brokers, topic)
	}
	harness.newReaderFn = func(topic string) (messageReader, error) {
		return newSaramaReader(harness.brokers, topic)
	}

	return harness, nil
}

// ResolveTopic returns the case-isolated physical topic. If even the suffix and
// logical topic exceed Kafka's limit, it returns that name intact; broker-facing
// harness methods reject it before making a Kafka request.
func (harness *Harness) ResolveTopic(logicalTopic string) string {
	physical, _ := harness.composePhysicalTopic(logicalTopic)
	return physical
}

// composePhysicalTopic fits the readable prefix around the immutable suffix and logical topic.
func (harness *Harness) composePhysicalTopic(logicalTopic string) (string, error) {
	logical := strings.TrimSpace(logicalTopic)
	namespace, tail := harness.caseNamespace, logical
	if namespace != "" && logical != "" {
		tail = namespaceJoiner + logical
	}
	if len(namespace)+len(tail) <= maxKafkaTopicLength {
		return namespace + tail, nil
	}

	// The last dash precedes the complete random suffix; earlier dashes are part of the readable prefix.
	if dash := strings.LastIndexByte(namespace, '-'); dash >= 0 {
		suffix := namespace[dash+1:]
		room := maxKafkaTopicLength - len(suffix) - len(tail)
		if room > 1 {
			return namespace[:room-1] + "-" + suffix + tail, nil
		}
		namespace = suffix
	}
	physical := namespace + tail
	if len(physical) > maxKafkaTopicLength {
		return physical, fmt.Errorf("topic name is %d characters; Kafka requires <= %d", len(physical), maxKafkaTopicLength)
	}
	return physical, nil
}

// PublishJSON serializes the payload and sends the message to Kafka.
func (harness *Harness) PublishJSON(
	ctx context.Context,
	topic string,
	key *string,
	headers map[string]string,
	payload any,
) error {
	payloadRaw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}

	return harness.PublishRaw(ctx, PublishMessage{
		Topic:   topic,
		Key:     key,
		Headers: headers,
		Payload: payloadRaw,
	})
}

// PublishRaw sends the already serialized payload to Kafka.
func (harness *Harness) PublishRaw(ctx context.Context, message PublishMessage) error {
	_, err := harness.publish(ctx, message)
	return err
}

// publish sends a record through the common physical-topic and writer path.
func (harness *Harness) publish(ctx context.Context, message PublishMessage) (itest.PublishResult, error) {
	harness.mu.Lock()
	defer harness.mu.Unlock()

	if harness.writer == nil {
		return itest.PublishResult{}, errBrokerClosed
	}
	logical := strings.TrimSpace(message.Topic)
	physical, err := harness.ensureLogicalTopic(ctx, logical)
	if err != nil {
		return itest.PublishResult{}, err
	}

	partition, offset, err := harness.writer.SendMessage(ctx, harnessMessage{
		Topic:   physical,
		Key:     cloneOptionalStringAsBytes(message.Key),
		Value:   bytes.Clone(message.Payload),
		Headers: mapToKafkaHeaders(message.Headers),
		Offset:  0,
	})
	if err != nil {
		return itest.PublishResult{}, fmt.Errorf("write kafka message: %w", err)
	}
	return itest.PublishResult{
		Topic: logical, Partition: &partition, Offset: &offset,
		Metadata: map[string]any{"physical_topic": physical},
	}, nil
}

// PlanOutbound saves the wait and activates the reader with a "from now" boundary.
func (harness *Harness) PlanOutbound(ctx context.Context, expectation probe.OutboundExpectation) error {
	normalized, err := probe.NormalizeExpectation(expectation)
	if err != nil {
		return err
	}
	harness.mu.Lock()
	defer harness.mu.Unlock()

	if harness.writer == nil {
		return errBrokerClosed
	}
	normalized.Topic, err = harness.ensureLogicalTopic(ctx, normalized.Topic)
	if err != nil {
		return err
	}
	reader, err := harness.newReaderFn(normalized.Topic)
	if err != nil {
		return fmt.Errorf("create reader: %w", err)
	}

	if err = harness.closeReaderLocked(); err != nil {
		if closeErr := reader.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close replacement reader: %w", closeErr))
		}
		return err
	}

	harness.reader = reader
	harness.plan = &normalized

	return nil
}

// AwaitOutbound performs intermediate checks on published messages.
func (harness *Harness) AwaitOutbound(ctx context.Context) (probe.CheckResult, error) {
	harness.mu.Lock()
	defer harness.mu.Unlock()

	if err := harness.pollMessagesLocked(ctx); err != nil {
		return probe.CheckResult{}, err
	}

	normalizedPlan, err := harness.requirePlanLocked()
	if err != nil {
		return probe.CheckResult{}, err
	}

	windowExpired := false
	if deadline, ok := ctx.Deadline(); ok {
		windowExpired = !time.Now().Before(deadline)
	}

	result, err := probe.EvaluateAwait(normalizedPlan, harness.observed, windowExpired)
	return harness.normalizeResultTopics(normalizedPlan.Topic, result), err
}

// VerifyOutbound performs final verification of published messages.
func (harness *Harness) VerifyOutbound(ctx context.Context) (probe.CheckResult, error) {
	harness.mu.Lock()
	defer harness.mu.Unlock()

	if err := harness.pollMessagesLocked(ctx); err != nil {
		return probe.CheckResult{}, err
	}

	normalizedPlan, err := harness.requirePlanLocked()
	if err != nil {
		return probe.CheckResult{}, err
	}

	result, err := probe.EvaluateVerify(normalizedPlan, harness.observed)
	return harness.normalizeResultTopics(normalizedPlan.Topic, result), err
}

// normalizeResultTopics returns messages with logical topics without a case namespace prefix.
func (harness *Harness) normalizeResultTopics(physicalTopic string, result probe.CheckResult) probe.CheckResult {
	if harness.caseNamespace == "" {
		return result
	}

	// The active physical topic has the namespace actually used, including any shortening.
	namespace, _, _ := strings.Cut(physicalTopic, namespaceJoiner)
	prefix := namespace + namespaceJoiner
	normalizedMessages := make([]probe.Message, len(result.ObservedMessages))
	for index, message := range result.ObservedMessages {
		normalizedMessages[index] = message
		normalizedMessages[index].Topic = strings.TrimPrefix(message.Topic, prefix)
	}

	result.ObservedMessages = normalizedMessages
	return result
}

// CleanupBroker releases the consumer/producer harness resources.
func (harness *Harness) CleanupBroker(_ context.Context) error {
	harness.mu.Lock()
	defer harness.mu.Unlock()

	joinedErr := harness.closeReaderLocked()
	if harness.writer != nil {
		if err := harness.writer.Close(); err != nil {
			joinedErr = errors.Join(joinedErr, fmt.Errorf("close writer: %w", err))
		}
		harness.writer = nil
	}
	return joinedErr
}

// closeReaderLocked closes and clears the active observation state.
func (harness *Harness) closeReaderLocked() error {
	reader := harness.reader
	harness.reader = nil
	harness.plan = nil
	harness.observed = nil
	if reader != nil {
		if err := reader.Close(); err != nil {
			return fmt.Errorf("close reader: %w", err)
		}
	}
	return nil
}

// pollMessagesLocked reads available messages and updates the local snapshot.
func (harness *Harness) pollMessagesLocked(ctx context.Context) error {
	if harness.reader == nil {
		return errors.New("kafka reader is not initialized")
	}

	for {
		fetchCtx, cancel := context.WithTimeout(ctx, pollBatchTimeout)
		message, err := harness.reader.FetchMessage(fetchCtx)
		cancel()
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil
			}
			return fmt.Errorf("fetch kafka message: %w", err)
		}

		harness.observed = append(harness.observed, mapFromKafkaMessage(message))
	}
}

// requirePlanLocked checks for an active wait plan.
func (harness *Harness) requirePlanLocked() (probe.OutboundExpectation, error) {
	if harness.plan == nil {
		return probe.OutboundExpectation{}, errors.New("outbound plan is not initialized")
	}

	return *harness.plan, nil
}

// normalizeBrokers filters empty broker addresses and returns a copy with normalization.
func normalizeBrokers(brokers []string) []string {
	normalized := make([]string, 0, len(brokers))
	for _, broker := range brokers {
		trimmedBroker := strings.TrimSpace(broker)
		if trimmedBroker == "" {
			continue
		}
		normalized = append(normalized, trimmedBroker)
	}

	return normalized
}

// newCaseNamespace isolates physical topics across harnesses and test processes on the same broker.
func newCaseNamespace(caseName string) string {
	var suffix [12]byte
	_, _ = rand.Read(suffix[:]) // Read always fills the buffer and never returns an error.
	return normalizeNamespace(caseName) + "-" + hex.EncodeToString(suffix[:])
}

// normalizeNamespace brings the namespace to a Kafka topic-safe format.
func normalizeNamespace(namespace string) string {
	normalized := strings.ToLower(strings.TrimSpace(namespace))
	if normalized == "" {
		return ""
	}

	var builder strings.Builder
	builder.Grow(len(normalized))

	previousDash := false
	for _, symbol := range normalized {
		isAlphaNum := symbol >= 'a' && symbol <= 'z' || symbol >= '0' && symbol <= '9'
		// Kafka treats periods and underscores as equivalent in topic names.
		if isAlphaNum || symbol == '-' {
			builder.WriteRune(symbol)
			previousDash = symbol == '-'
			continue
		}

		if previousDash {
			continue
		}

		builder.WriteByte('-')
		previousDash = true
	}

	return strings.Trim(builder.String(), "-")
}

// ensureTopic ensures that topic exists in the Kafka cluster.
func ensureTopic(ctx context.Context, brokers []string, topic string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Let the worker own the admin until the request completes, even after cancellation.
	return runWithContext(ctx, func() (resultErr error) {
		admin, err := sarama.NewClusterAdmin(brokers, newSaramaConfig())
		if err != nil {
			return fmt.Errorf("create cluster admin: %w", err)
		}
		defer func() {
			if closeErr := admin.Close(); closeErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("close cluster admin: %w", closeErr))
			}
		}()

		topicConfig := &sarama.TopicDetail{ //nolint:exhaustruct_v5 // optional topic fields use zero-values
			NumPartitions:     1,
			ReplicationFactor: 1,
		}
		if err = admin.CreateTopic(topic, topicConfig, false); err != nil && !isTopicAlreadyExistsError(err) {
			return fmt.Errorf("create topic: %w", err)
		}
		return nil
	})
}

// isTopicAlreadyExistsError specifies an error for an already existing topic.
func isTopicAlreadyExistsError(err error) bool {
	if err == nil {
		return false
	}

	return errors.Is(err, sarama.ErrTopicAlreadyExists) || strings.Contains(strings.ToLower(err.Error()), "already exists")
}

// cloneOptionalStringAsBytes copies the optional string key to []byte.
func cloneOptionalStringAsBytes(value *string) []byte {
	if value == nil {
		return nil
	}

	return []byte(*value)
}

// saramaMessageWriter adapts sarama.SyncProducer to messageWriter.
type saramaMessageWriter struct {
	producer sarama.SyncProducer
	// inFlight tracks sends that can outlive their caller's context.
	inFlight sync.WaitGroup
}

// newSaramaWriter creates a writer adapter over sarama.SyncProducer.
func newSaramaWriter(producer sarama.SyncProducer) *saramaMessageWriter {
	return &saramaMessageWriter{producer: producer, inFlight: sync.WaitGroup{}}
}

// SendMessage sends one record via the sync producer and returns its acknowledged position.
func (writer *saramaMessageWriter) SendMessage(
	ctx context.Context, message harnessMessage,
) (partition int32, offset int64, err error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return 0, 0, ctxErr
	}
	producerMessage := &sarama.ProducerMessage{ //nolint:exhaustruct_v5 // Sarama sets the position and other internals.
		Topic:   message.Topic,
		Headers: toSaramaRecordHeaders(message.Headers),
	}
	if message.Key != nil {
		producerMessage.Key = sarama.ByteEncoder(message.Key)
	}
	if message.Value != nil {
		producerMessage.Value = sarama.ByteEncoder(message.Value)
	}

	// Keep the acknowledgement local to the worker until the wait completes.
	var acknowledgedPartition int32
	var acknowledgedOffset int64
	writer.inFlight.Add(1)
	err = runWithContext(ctx, func() error {
		defer writer.inFlight.Done()
		var sendErr error
		acknowledgedPartition, acknowledgedOffset, sendErr = writer.producer.SendMessage(producerMessage)
		return sendErr
	})
	if err != nil {
		return 0, 0, err
	}
	return acknowledgedPartition, acknowledgedOffset, nil
}

// Close waits for in-flight sends before closing the producer. The harness must
// prevent new calls to SendMessage while closing.
func (writer *saramaMessageWriter) Close() error {
	writer.inFlight.Wait()
	return writer.producer.Close()
}

// runWithContext stops waiting on cancellation, but does not stop the Kafka
// operation. A submitted record may still be committed after cancellation.
func runWithContext(ctx context.Context, operation func() error) error {
	resultCh := make(chan error, 1)
	go func() {
		resultCh <- operation()
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-resultCh:
		return err
	}
}

// saramaMessageReader adapts consumer Sarama to messageReader.
type saramaMessageReader struct {
	consumer          sarama.Consumer
	partitionConsumer sarama.PartitionConsumer
}

// newSaramaReader creates a reader by topic and reads from the newest offset.
func newSaramaReader(brokers []string, topic string) (messageReader, error) {
	consumer, err := sarama.NewConsumer(brokers, newSaramaConfig())
	if err != nil {
		return nil, fmt.Errorf("create kafka consumer: %w", err)
	}

	partitionConsumer, err := consumer.ConsumePartition(topic, 0, sarama.OffsetNewest)
	if err != nil {
		_ = consumer.Close()
		return nil, fmt.Errorf("create partition consumer: %w", err)
	}

	return &saramaMessageReader{
		consumer:          consumer,
		partitionConsumer: partitionConsumer,
	}, nil
}

// FetchMessage receives one message or completes waiting on ctx.
func (reader *saramaMessageReader) FetchMessage(ctx context.Context) (harnessMessage, error) {
	select {
	case <-ctx.Done():
		return harnessMessage{}, ctx.Err()
	case consumerErr, ok := <-reader.partitionConsumer.Errors():
		if !ok {
			return harnessMessage{}, io.EOF
		}

		return harnessMessage{}, consumerErr.Err
	case message, ok := <-reader.partitionConsumer.Messages():
		if !ok {
			return harnessMessage{}, io.EOF
		}

		return harnessMessage{
			Topic:   message.Topic,
			Key:     bytes.Clone(message.Key),
			Value:   append([]byte(nil), message.Value...),
			Headers: fromSaramaRecordHeaders(message.Headers),
			Offset:  message.Offset,
		}, nil
	}
}

// Close releases the partition consumer and consumer resources.
func (reader *saramaMessageReader) Close() error {
	var joinedErr error
	if reader.partitionConsumer != nil {
		if err := reader.partitionConsumer.Close(); err != nil {
			joinedErr = errors.Join(joinedErr, fmt.Errorf("close partition consumer: %w", err))
		}
		reader.partitionConsumer = nil
	}
	if reader.consumer != nil {
		if err := reader.consumer.Close(); err != nil {
			joinedErr = errors.Join(joinedErr, fmt.Errorf("close consumer: %w", err))
		}
		reader.consumer = nil
	}

	return joinedErr
}

// newSaramaConfig returns the Sarama configuration for producer/consumer/admin operations.
func newSaramaConfig() *sarama.Config {
	config := sarama.NewConfig()
	config.Net.DialTimeout = saramaNetworkTimeout
	config.Net.ReadTimeout = saramaNetworkTimeout
	config.Net.WriteTimeout = saramaNetworkTimeout
	config.Producer.RequiredAcks = sarama.WaitForAll
	config.Producer.Timeout = saramaNetworkTimeout
	// Each fixture record gets only one producer attempt.
	config.Producer.Retry.Max = 0
	config.Producer.Return.Errors = true
	config.Producer.Return.Successes = true
	config.Consumer.Return.Errors = true
	return config
}

// toSaramaRecordHeaders converts harness headers to Sarama headers, preserving null and empty values.
func toSaramaRecordHeaders(headers []harnessHeader) []sarama.RecordHeader {
	if len(headers) == 0 {
		return nil
	}

	result := make([]sarama.RecordHeader, len(headers))
	for index, header := range headers {
		result[index] = sarama.RecordHeader{Key: []byte(header.Key), Value: bytes.Clone(header.Value)}
	}

	return result
}

// fromSaramaRecordHeaders converts sarama headers to headers harness.
func fromSaramaRecordHeaders(headers []*sarama.RecordHeader) []harnessHeader {
	if len(headers) == 0 {
		return nil
	}

	result := make([]harnessHeader, 0, len(headers))
	for _, header := range headers {
		if header == nil {
			continue
		}

		result = append(result, harnessHeader{Key: string(header.Key), Value: append([]byte(nil), header.Value...)})
	}

	return result
}

// mapToKafkaHeaders converts the map of headers to []harnessHeader.
func mapToKafkaHeaders(headers map[string]string) []harnessHeader {
	if len(headers) == 0 {
		return nil
	}

	result := make([]harnessHeader, 0, len(headers))
	for key, value := range headers {
		result = append(result, harnessHeader{Key: key, Value: []byte(value)})
	}

	return result
}

// mapFromKafkaMessage converts kafka.Message to a transport-agnostic probe.Message.
func mapFromKafkaMessage(message harnessMessage) probe.Message {
	var keyPtr *string
	if message.Key != nil {
		keyCopy := string(message.Key)
		keyPtr = &keyCopy
	}

	headers := make(map[string]string, len(message.Headers))
	for _, header := range message.Headers {
		headers[header.Key] = string(header.Value)
	}

	return probe.Message{
		Topic:   message.Topic,
		Key:     keyPtr,
		Headers: headers,
		Payload: bytes.Clone(message.Value),
		Offset:  message.Offset,
	}
}
