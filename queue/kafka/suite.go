// Package kafka runs Kafka test suites and provides inbound and outbound case harnesses.
package kafka

import (
	"context"
	"errors"
	"fmt"
	"time"

	testkafka "github.com/testcontainers/testcontainers-go/modules/kafka"
)

// defaultImage is the Kafka image used when no override is given.
const defaultImage = "confluentinc/confluent-local:7.5.0"

// startupCleanupTimeout bounds container cleanup after failed startup.
const startupCleanupTimeout = 30 * time.Second

// suiteConfig holds container startup options for a suite.
type suiteConfig struct {
	// image identifies the Kafka container image.
	image string
	// clusterID overrides the container module's default CLUSTER_ID environment value.
	clusterID string
}

// SuiteOption configures a Kafka test suite.
type SuiteOption func(*suiteConfig)

// WithClusterID forwards id to the testcontainers Kafka module's WithClusterID,
// which sets the container's CLUSTER_ID environment variable. The v0.45.0
// module still formats confluent-local storage with a random UUID.
func WithClusterID(id string) SuiteOption {
	return func(config *suiteConfig) { config.clusterID = id }
}

// WithImage selects the Kafka container image for the suite.
func WithImage(image string) SuiteOption {
	return func(config *suiteConfig) { config.image = image }
}

// run starts Kafka with the selected image and optional CLUSTER_ID environment override.
func (config suiteConfig) run(ctx context.Context) (*testkafka.KafkaContainer, error) {
	if config.clusterID == "" {
		return testkafka.Run(ctx, config.image)
	}
	return testkafka.Run(ctx, config.image, testkafka.WithClusterID(config.clusterID))
}

// Suite manages the lifecycle of a Kafka container at the test suite level.
type Suite struct {
	// container is the running broker owned by the suite.
	container *testkafka.KafkaContainer
	// brokers is the bootstrap list distributed to case harnesses.
	brokers []string
}

// StartSuite starts a Kafka container with the selected suite options.
func StartSuite(ctx context.Context, opts ...SuiteOption) (*Suite, error) {
	config := suiteConfig{image: defaultImage, clusterID: ""}
	for _, opt := range opts {
		opt(&config)
	}
	container, err := config.run(ctx)
	suite := &Suite{container: container, brokers: nil}
	if err != nil {
		return nil, suite.cleanupStartup(ctx, fmt.Errorf("start kafka container: %w", err))
	}

	brokers, err := container.Brokers(ctx)
	if err != nil {
		return nil, suite.cleanupStartup(ctx, fmt.Errorf("read kafka brokers: %w", err))
	}
	suite.brokers = brokers
	return suite, nil
}

// cleanupStartup tears down a partially started suite even if startup was canceled.
func (suite *Suite) cleanupStartup(ctx context.Context, startupErr error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), startupCleanupTimeout)
	defer cancel()
	return errors.Join(startupErr, suite.Close(ctx))
}

// Brokers returns a copy of the bootstrap brokers list.
func (suite *Suite) Brokers() []string {
	if suite == nil {
		return nil
	}

	return append([]string(nil), suite.brokers...)
}

// NewHarness creates a case-level harness with namespace-isolated topics.
func (suite *Suite) NewHarness(caseNamespace string) (*Harness, error) {
	if suite == nil {
		return nil, errors.New("kafka suite is nil")
	}

	return NewHarness(suite.brokers, caseNamespace)
}

// Close terminates the Kafka container and releases resources.
func (suite *Suite) Close(ctx context.Context) error {
	if suite == nil || suite.container == nil {
		return nil
	}

	if err := suite.container.Terminate(ctx); err != nil {
		return fmt.Errorf("terminate kafka container: %w", err)
	}

	suite.container = nil
	suite.brokers = nil
	return nil
}
