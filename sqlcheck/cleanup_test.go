package sqlcheck_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestQueryCleanup checks order and error identity across observable failure combinations.
func TestQueryCleanup(t *testing.T) {
	t.Parallel()
	scanErr := errors.New("test scan error")
	nextErr := errors.New("test next error")
	closeErr := errors.New("test close error")
	releaseErr := errors.New("test release error")
	queryErr := errors.New("test query error")
	for _, tc := range []struct {
		name                              string
		columns                           []string
		scan, next, close, release, query error
		wantDiagnostic                    string
	}{
		{name: "normal", columns: []string{"x"}, scan: nil, next: nil, close: nil, release: nil, query: nil, wantDiagnostic: ""},
		{name: "release only", columns: []string{"x"}, scan: nil, next: nil, close: nil, release: releaseErr, query: nil, wantDiagnostic: ""},
		{name: "EOF close and release", columns: []string{"x"}, scan: nil, next: nil, close: closeErr, release: releaseErr, query: nil, wantDiagnostic: ""},
		{name: "early close and release", columns: []string{"x", "x"}, scan: nil, next: nil, close: closeErr, release: releaseErr, query: nil, wantDiagnostic: "aliases"},
		{name: "scan close and release", columns: []string{"x"}, scan: scanErr, next: nil, close: closeErr, release: releaseErr, query: nil, wantDiagnostic: ""},
		{name: "iteration and release", columns: []string{"x"}, scan: nil, next: nextErr, close: nil, release: releaseErr, query: nil, wantDiagnostic: ""},
		{name: "query and release", columns: nil, scan: nil, next: nil, close: nil, release: releaseErr, query: queryErr, wantDiagnostic: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			var events []string
			db := openHarness(t, &scriptedConn{exec: nil, query: func(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
				events = append(events, "query")
				if tc.query != nil {
					return nil, tc.query
				}
				rows := &resultRows{columns: tc.columns, data: nil, nextErr: tc.next, close: func() error {
					events = append(events, "close")
					return tc.close
				}}
				if tc.scan != nil {
					return &failedScanRows{resultRows: rows, scanErr: tc.scan}, nil //nolint:nilerr // ScanColumn, not QueryContext, fails.
				}
				return rows, nil
			}}).DB
			h := releaseHarness{acquire: func(context.Context) (*sql.DB, func() error, error) {
				events = append(events, "acquire")
				return db, func() error {
					events = append(events, "release")
					return tc.release
				}, nil
			}}

			// Act
			_, _, err := runHandler(t, "QuerySQL", h, `{"sql":"fixture query"}`)

			// Assert
			wantOrder := []string{"acquire", "query", "close", "release"}
			if tc.query != nil {
				wantOrder = []string{"acquire", "query", "release"}
			}
			assert.Equal(t, wantOrder, events)
			for _, cause := range []error{tc.scan, tc.next, tc.close, tc.release, tc.query} {
				if cause != nil {
					require.ErrorIs(t, err, cause)
				}
			}
			if tc.wantDiagnostic != "" {
				require.ErrorContains(t, err, tc.wantDiagnostic)
			}
			if tc.name == "normal" {
				assert.NoError(t, err)
			}
		})
	}
}

// TestExecCleanup ensures execution failures and release failures both remain observable.
func TestExecCleanup(t *testing.T) {
	t.Parallel()
	// Arrange
	execErr := errors.New("test exec error")
	releaseErr := errors.New("test release error")
	var events []string
	db := openHarness(t, &scriptedConn{exec: func(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
		events = append(events, "exec")
		return nil, execErr
	}, query: nil}).DB
	h := releaseHarness{acquire: func(context.Context) (*sql.DB, func() error, error) {
		events = append(events, "acquire")
		return db, func() error {
			events = append(events, "release")
			return releaseErr
		}, nil
	}}

	// Act
	_, _, err := runHandler(t, "ExecSQL", h, `{"sql":"fixture statement"}`)

	// Assert
	assert.Equal(t, []string{"acquire", "exec", "release"}, events)
	require.ErrorIs(t, err, execErr)
	require.ErrorIs(t, err, releaseErr)
}

// TestAcquireFailure verifies that neither SQL handler swallows an acquisition failure.
func TestAcquireFailure(t *testing.T) {
	t.Parallel()
	// Arrange
	acquireErr := errors.New("test acquire error")
	h := releaseHarness{acquire: func(context.Context) (*sql.DB, func() error, error) {
		return nil, nil, acquireErr
	}}

	// Act
	_, _, execErr := runHandler(t, "ExecSQL", h, `{"sql":"fixture statement"}`)
	_, _, queryErr := runHandler(t, "QuerySQL", h, `{"sql":"fixture query"}`)

	// Assert
	require.ErrorIs(t, execErr, acquireErr)
	require.ErrorIs(t, queryErr, acquireErr)
}
