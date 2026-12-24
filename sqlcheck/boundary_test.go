package sqlcheck_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/sqlcheck"
)

// sqlBoundaryCases distinguishes malformed runtime fixtures from inspectable driver errors.
//
//go:embed testdata/boundary
var sqlBoundaryCases embed.FS

// TestSQLTemplateDecodeBoundary checks that an await fixture error bypasses acquisition and error inspection.
func TestSQLTemplateDecodeBoundary(t *testing.T) {
	t.Parallel()
	const childEnv = "ITESTKIT_TEST_SQL_BOUNDARY_CHILD"
	if os.Getenv(childEnv) == "1" {
		// Arrange
		acquisitions, inspections := 0, 0
		t.Cleanup(func() {
			require.Zero(t, acquisitions, "unexpected database acquisition")
			require.Zero(t, inspections, "unexpected invocation error inspection")
		})
		harness := releaseHarness{acquire: func(context.Context) (*sql.DB, func() error, error) {
			acquisitions++
			return nil, nil, errors.New("unexpected acquisition")
		}}
		inspector := sqlErrorStatus{onInspect: func() { inspections++ }}
		registry, err := itestkit.ComposeRegistries(sqlcheck.NewRegistry[releaseHarness](),
			itestkit.NewMapRegistry(map[string]itestkit.Handler[releaseHarness]{"Echo": itestkit.JSONHandler(
				func(_ context.Context, _ releaseHarness, request any) (any, error) { return request, nil },
			)}))
		require.NoError(t, err)
		cases, err := itestkit.LoadCases(sqlBoundaryCases, "testdata/boundary/invalid", registry, itestkit.WithStatusCodec(inspector))
		require.NoError(t, err)

		// Act: RunCases marks the test process failed on fixture rejection.
		itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), sqlBoundaryFactory{harness: harness}, itestkit.WithErrorInspector(inspector))
		return
	}

	// Arrange: isolate the intentionally failing fixture from the parent test.
	binary, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestSQLTemplateDecodeBoundary$")
	cmd.Env = append(cmd.Environ(), childEnv+"=1")

	// Act
	output, err := cmd.CombinedOutput()

	// Assert
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit, "%s", output)
	require.Contains(t, string(output), "args[0]")
	require.Contains(t, string(output), "decode dynamic request")
	require.NotContains(t, string(output), "retry exhausted")
	require.NotContains(t, string(output), "unexpected database acquisition")
	require.NotContains(t, string(output), "unexpected invocation error inspection")
}

// TestSQLDriverErrorInspection keeps actual SQL driver errors eligible for expect_error.
func TestSQLDriverErrorInspection(t *testing.T) {
	t.Parallel()
	// Arrange
	queries, inspections := 0, 0
	pool := openHarness(t, &scriptedConn{exec: nil, query: func(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
		queries++
		return nil, errors.New("driver unavailable")
	}})
	harness := releaseHarness{acquire: pool.AcquireSQLDB}
	inspector := sqlErrorStatus{onInspect: func() { inspections++ }}
	cases, err := itestkit.LoadCases(sqlBoundaryCases, "testdata/boundary/valid", sqlcheck.NewRegistry[releaseHarness](),
		itestkit.WithStatusCodec(inspector))
	require.NoError(t, err)

	// Act
	itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), sqlBoundaryFactory{harness: harness}, itestkit.WithErrorInspector(inspector))

	// Assert
	require.Equal(t, 1, queries)
	require.Equal(t, 1, inspections)
}

// sqlBoundaryFactory supplies the test's database provider to the case.
type sqlBoundaryFactory struct{ harness releaseHarness }

// sqlBoundaryFactoryCheck verifies the case factory contract.
var _ itestkit.SuiteCaseHarnessFactory[struct{}, releaseHarness] = sqlBoundaryFactory{}

// NewCaseHarness returns the provider configured for the test.
func (f sqlBoundaryFactory) NewCaseHarness(*testing.T, struct{}) releaseHarness { return f.harness }

// sqlErrorStatus recognizes generic invocation errors and observes inspection.
type sqlErrorStatus struct{ onInspect func() }

// SQL boundary tests use the same status vocabulary at load and execution time.
var (
	_ itestkit.StatusCodec    = sqlErrorStatus{}
	_ itestkit.ErrorInspector = sqlErrorStatus{}
)

// Parse accepts the fixture status vocabulary.
func (sqlErrorStatus) Parse(code string) (string, error) { return code, nil }

// Success reports the fixture's successful status.
func (sqlErrorStatus) Success() string { return "OK" }

// FromError classifies invocation errors under the generic fixture status.
func (s sqlErrorStatus) FromError(err error) (string, string, bool) {
	s.onInspect()
	return "ERROR", err.Error(), true
}
