package kafka

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSuiteOptions checks that suite options independently select the cluster ID and image.
func TestSuiteOptions(t *testing.T) {
	t.Parallel()

	// Arrange
	config := suiteConfig{image: "default-image", clusterID: ""}
	const image, clusterID = "suite-image", "suite-cluster"

	// Act
	WithClusterID(clusterID)(&config)
	WithImage(image)(&config)

	// Assert
	require.Equal(t, suiteConfig{image: image, clusterID: clusterID}, config)
}
