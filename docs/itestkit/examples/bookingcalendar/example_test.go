package bookingcalendar

import (
	"embed"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/testcalendar"
	"github.com/stretchr/testify/require"
)

const casesRootDir = "cases"

//go:embed cases/*
var casesFS embed.FS

// TestBookingCalendarExample shows how calendar macros and an injected now-provider work together.
func TestBookingCalendarExample(t *testing.T) {
	t.Parallel()

	codec := bookingStatusCodec{}
	calendar := testcalendar.New()
	// Arrange: load the embedded scenarios into the handler registry.
	cases, err := itestkit.LoadCases(calendar.WrapSource(casesFS), casesRootDir, newRegistry(), itestkit.WithStatusCodec(codec))
	require.NoError(t, err)

	itests := harnessFactory{}
	// Act and assert: execute each scenario and check its fixture expectations.
	itestkit.RunCases(
		t,
		cases,
		itestkit.NoopLifecycle(),
		itests,
		itestkit.WithErrorInspector(bookingErrorInspector{}),
	)
}
