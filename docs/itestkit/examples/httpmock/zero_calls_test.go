package httpmockexample

import (
	"testing"

	itestkithttpmock "github.com/n-r-w/itestkit/v2/httpmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestZeroOutboundCallsExample verifies an empty strict plan without starting a listener.
func TestZeroOutboundCallsExample(t *testing.T) {
	t.Parallel()

	// Arrange.
	server := itestkithttpmock.NewHandler()
	require.NoError(t, server.Plan(t.Context(), itestkithttpmock.Plan{
		Calls:    []itestkithttpmock.CallExpectation{},
		Ordering: itestkithttpmock.OrderingStrict,
	}))

	// Act.
	result, err := server.Verify(t.Context())

	// Assert.
	require.NoError(t, err)
	assert.Empty(t, server.URL())
	assert.Zero(t, result.MatchedCount)
}
