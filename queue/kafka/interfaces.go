package kafka

//go:generate go tool mockgen -source=interfaces.go -destination=interfaces_mock_test.go -package=kafka

import (
	"context"
)

// harnessHeader describes the kafka message header in transport-agnostic format.
type harnessHeader struct {
	// Key is the header name.
	Key string
	// Value is the unencoded header content.
	Value []byte
}

// harnessMessage describes a kafka message in the transport-agnostic harness format.
type harnessMessage struct {
	// Topic is the physical Kafka topic.
	Topic string
	// Key is nil when absent and otherwise contains the record key bytes.
	Key []byte
	// Value contains the raw record body.
	Value []byte
	// Headers contains the record attributes.
	Headers []harnessHeader
	// Offset is populated for consumed records.
	Offset int64
}

// messageWriter describes the minimal Kafka producer contract for harness.
type messageWriter interface {
	// SendMessage publishes one record and returns its Kafka position.
	SendMessage(ctx context.Context, message harnessMessage) (partition int32, offset int64, err error)
	Close() error
}

// messageReader describes the minimal Kafka reader contract for harness.
type messageReader interface {
	FetchMessage(ctx context.Context) (harnessMessage, error)
	Close() error
}
