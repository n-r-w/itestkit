package custom

import (
	"context"
	"testing"

	"github.com/n-r-w/itestkit/v2"
)

// newExampleRegistry builds the minimal handler set for cases.
func newExampleRegistry() itestkit.MapRegistry[*echoClient] {
	return itestkit.NewMapRegistry(map[string]itestkit.Handler[*echoClient]{
		"SetPrefix":      setPrefixHandler{},
		"Echo":           echoHandler{},
		"PublishEvent":   publishEventHandler{},
		"AwaitProcessed": awaitProcessedHandler{},
		"VerifyState": itestkit.JSONHandler(func(
			ctx context.Context, client *echoClient, _ struct{},
		) (*verifyStateResponse, error) {
			return client.VerifyState(ctx)
		}),
	})
}

// exampleHarnessFactory creates a fresh client for each case.
type exampleHarnessFactory struct{}

var (
	_ itestkit.SuiteCaseHarnessFactory[struct{}, *echoClient] = (*exampleHarnessFactory)(nil)
)

// NewCaseHarness creates isolated state for one scenario.
func (exampleHarnessFactory) NewCaseHarness(_ *testing.T, _ struct{}) *echoClient {
	return &echoClient{
		prefix:       "",
		publishedID:  "",
		processed:    false,
		awaitAttempt: 0,
	}
}
