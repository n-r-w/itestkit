package httpmockexample

import (
	"fmt"
	"testing"

	itestkithttpmock "github.com/n-r-w/itestkit/v2/httpmock"
)

// harness links the order client and separately planned outbound targets.
type harness struct {
	// server handles payment calls and is the default target.
	server *itestkithttpmock.Server
	// audit is a distinct outbound target with its own call journal.
	audit  *itestkithttpmock.Server
	client *orderClient
}

// HTTPMock returns the per-case HTTP mock server used by preset handlers.
func (testHarness *harness) HTTPMock() *itestkithttpmock.Server {
	return testHarness.server
}

// HTTPMockByName resolves the mock selected by a fixture's target field.
func (testHarness *harness) HTTPMockByName(name string) (*itestkithttpmock.Server, error) {
	switch name {
	case "payments":
		return testHarness.server, nil
	case "audit":
		return testHarness.audit, nil
	default:
		return nil, fmt.Errorf("unknown outbound target %q", name)
	}
}

// harnessFactory creates the mock targets for each case.
type harnessFactory struct{}

// NewCaseHarness creates isolated HTTP mock state for one JSONC case.
func (harnessFactory) NewCaseHarness(t *testing.T, _ struct{}) *harness {
	t.Helper()

	server := itestkithttpmock.NewServer(t)
	return &harness{
		server: server,
		audit:  itestkithttpmock.NewHandler(),
		client: newOrderClient(server.URL()),
	}
}
