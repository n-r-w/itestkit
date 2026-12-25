package sqlcheckexample

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/sqlcheck"
	"github.com/stretchr/testify/require"
)

// casesFS holds the SQL scenario and its expected results.
//
//go:embed cases/*.jsonc
var casesFS embed.FS

// TestSQLCheckExample runs a parameterized write and read through database/sql.
func TestSQLCheckExample(t *testing.T) {
	t.Parallel()

	// Arrange: load the SQL fixtures against the standard preset registry.
	cases, err := itestkit.LoadCases(casesFS, "cases", sqlcheck.NewRegistry[sqlcheck.StaticDB]())
	require.NoError(t, err)

	// Act and assert: the runner checks the write count and the queried rows.
	itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), sqlHarnessFactory{})
}

// sqlHarnessFactory supplies an isolated database handle for each case.
type sqlHarnessFactory struct{}

// sqlHarnessFactoryContract checks the runner's case factory contract.
var _ itestkit.SuiteCaseHarnessFactory[struct{}, sqlcheck.StaticDB] = sqlHarnessFactory{}

// NewCaseHarness acquires a handle that lives for the entire case.
func (sqlHarnessFactory) NewCaseHarness(t *testing.T, _ struct{}) sqlcheck.StaticDB {
	t.Helper()
	db := sql.OpenDB(orderConnector{})
	// State is local to the fake connection; all steps share that connection.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return sqlcheck.StaticDB{DB: db}
}

// orderConnector opens an isolated fake connection without driver registration.
type orderConnector struct{}

// orderConnectorContract checks that the connector can be passed to sql.OpenDB.
var _ driver.Connector = orderConnector{}

// Connect opens a connection for the case.
func (orderConnector) Connect(context.Context) (driver.Conn, error) { return orderDriver{}.Open("") }

// Driver returns the connector's backing driver.
func (orderConnector) Driver() driver.Driver { return orderDriver{} }

// orderDriver creates independent in-memory order storage for a connection.
type orderDriver struct{}

// driverContract ensures the connector supplies a driver.
var _ driver.Driver = orderDriver{}

// Open returns a clean fake connection.
func (orderDriver) Open(string) (driver.Conn, error) {
	return &orderConn{orders: make(map[int64]int64)}, nil
}

// orderConn handles only the parameterized statements used by the fixture.
type orderConn struct {
	// orders maps each inserted order ID to its amount in minor currency units.
	orders map[int64]int64
}

// orderConnContract ensures database/sql can dispatch directly to the context-aware methods.
var (
	_ driver.Conn           = (*orderConn)(nil)
	_ driver.ExecerContext  = (*orderConn)(nil)
	_ driver.QueryerContext = (*orderConn)(nil)
)

// Prepare is unsupported because this fake executes statements directly.
func (*orderConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }

// Close has no external resources to release.
func (*orderConn) Close() error { return nil }

// Begin rejects transactions; the example uses autocommit.
func (*orderConn) Begin() (driver.Tx, error) {
	return nil, errors.New("transactions are not supported")
}

// ExecContext inserts the bound ID and amount and reports one affected row.
func (c *orderConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if query != "INSERT INTO orders (id, amount) VALUES (?, ?)" || len(args) != 2 {
		return nil, fmt.Errorf("unsupported insert %q", query)
	}
	id, idOK := args[0].Value.(int64)
	amount, amountOK := args[1].Value.(int64)
	if !idOK || !amountOK {
		return nil, errors.New("insert needs integer arguments for id and amount")
	}
	c.orders[id] = amount
	return driver.RowsAffected(1), nil
}

// QueryContext reads the row matching the bound ID, if present.
func (c *orderConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if query != "SELECT id, amount FROM orders WHERE id = ?" || len(args) != 1 {
		return nil, fmt.Errorf("unsupported query %q", query)
	}
	id, ok := args[0].Value.(int64)
	if !ok {
		return nil, errors.New("query needs an integer argument for id")
	}
	amount, found := c.orders[id]
	return &orderRows{id: id, amount: amount, pending: found}, nil
}

// orderRows exposes at most one row to database/sql.
type orderRows struct {
	// id and amount form the single matching row.
	id, amount int64
	// pending indicates that Next can still emit the row.
	pending bool
}

// rowsContract ensures database/sql can consume the fake cursor.
var _ driver.Rows = (*orderRows)(nil)

// Columns identifies the fixture-visible result fields.
func (*orderRows) Columns() []string { return []string{"id", "amount"} }

// Close has no cursor resources to release.
func (*orderRows) Close() error { return nil }

// Next writes the matching row once, then signals exhaustion.
func (r *orderRows) Next(dest []driver.Value) error {
	if !r.pending {
		return io.EOF
	}
	dest[0], dest[1] = r.id, r.amount
	r.pending = false
	return nil
}
