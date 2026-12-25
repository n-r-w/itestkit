package sqlcheck_test

import (
	"context"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/sqlcheck"
	"github.com/stretchr/testify/require"
)

// sqlCases contains fixture-authored SQL and expectations for the core engine test.
//
//go:embed testdata/sql/*.jsonc
var sqlCases embed.FS

// TestSQLCases runs the real loader, expectations, await retry, and request templates over a fake SQL connection.
func TestSQLCases(t *testing.T) {
	t.Parallel()
	// Arrange
	cases, err := itestkit.LoadCases(sqlCases, "testdata/sql", sqlcheck.NewRegistry[sqlcheck.StaticDB]())
	require.NoError(t, err)

	// Act and assert: the core checks all fixture expectations.
	itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), sqlCaseFactory{})
}

// sqlCaseFactory creates an isolated connection for each core case.
type sqlCaseFactory struct{}

var _ itestkit.SuiteCaseHarnessFactory[struct{}, sqlcheck.StaticDB] = sqlCaseFactory{}

func (sqlCaseFactory) NewCaseHarness(t *testing.T, _ struct{}) sqlcheck.StaticDB {
	t.Helper()
	var id int64
	var amount string
	var observed int
	conn := &scriptedConn{
		exec: func(_ context.Context, text string, args []driver.NamedValue) (driver.Result, error) {
			if !strings.HasPrefix(text, "INSERT INTO records ") || len(args) != 2 {
				return nil, fmt.Errorf("unexpected insert: %q, args %v", text, args)
			}
			var idOK, amountOK bool
			id, idOK = args[0].Value.(int64)
			amount, amountOK = args[1].Value.(string)
			if !idOK || !amountOK {
				return nil, fmt.Errorf("unexpected argument types: %T, %T", args[0].Value, args[1].Value)
			}
			return driver.RowsAffected(1), nil
		},
		query: func(ctx context.Context, text string, args []driver.NamedValue) (driver.Rows, error) {
			if len(args) != 1 || args[0].Value != id {
				return nil, fmt.Errorf("query must bind previously inserted int64 ID, got %v", args)
			}
			switch text {
			case "SELECT id, amount FROM records WHERE id = ?":
				if _, ok := ctx.Deadline(); !ok {
					return nil, errors.New("await context deadline did not reach the driver")
				}
				observed++
				var data [][]driver.Value
				if observed > 1 {
					data = [][]driver.Value{{id, amount}}
				}
				return &resultRows{columns: []string{"id", "amount"}, data: data, nextErr: nil, close: nil}, nil
			case "SELECT amount FROM records WHERE id = ?":
				return &resultRows{columns: []string{"amount"}, data: [][]driver.Value{{amount}}, nextErr: nil, close: nil}, nil
			default:
				return nil, fmt.Errorf("unexpected query %q", text)
			}
		},
	}
	return openHarness(t, conn)
}
