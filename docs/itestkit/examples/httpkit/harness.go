package httpkitexample

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/n-r-w/itestkit/v2/httpkit"
)

// harness owns one isolated HTTP API instance and cookie jar for a JSONC case.
type harness struct {
	handler http.Handler
	// cookies stores session and CSRF cookies for this case.
	cookies *httpkit.CookieJar
	// baseURL points to the loopback server used by the live handler.
	baseURL string
}

// HTTPHandler returns the in-process HTTP API called by the CallHTTP handler.
func (testHarness *harness) HTTPHandler() http.Handler {
	return testHarness.handler
}

// HTTPBaseURL returns the origin used by the explicit live transport.
func (testHarness *harness) HTTPBaseURL() string { return testHarness.baseURL }

// HTTPCookieJar returns per-case cookies used only when JSONC requests set use_cookies.
func (testHarness *harness) HTTPCookieJar() *httpkit.CookieJar {
	return testHarness.cookies
}

// harnessFactory creates isolated HTTP state for each case.
type harnessFactory struct{}

// NewCaseHarness creates an isolated HTTP API and cookie jar for one JSONC case.
func (harnessFactory) NewCaseHarness(t *testing.T, _ struct{}) *harness {
	t.Helper()

	handler := newAPIHandler()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	return &harness{
		handler: handler,
		cookies: httpkit.NewCookieJar(),
		baseURL: server.URL,
	}
}
