package sqlcheck_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"testing"

	"github.com/n-r-w/itestkit/v2/sqlcheck"
)

// scriptedConn handles database/sql operations without a live database or driver registration.
type scriptedConn struct {
	exec  func(context.Context, string, []driver.NamedValue) (driver.Result, error)
	query func(context.Context, string, []driver.NamedValue) (driver.Rows, error)
}

var (
	_ driver.Conn           = (*scriptedConn)(nil)
	_ driver.ExecerContext  = (*scriptedConn)(nil)
	_ driver.QueryerContext = (*scriptedConn)(nil)
)

func (*scriptedConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected Prepare")
}
func (*scriptedConn) Close() error              { return nil }
func (*scriptedConn) Begin() (driver.Tx, error) { return nil, errors.New("unexpected Begin") }

func (c *scriptedConn) ExecContext(ctx context.Context, text string, args []driver.NamedValue) (driver.Result, error) {
	return c.exec(ctx, text, args)
}

func (c *scriptedConn) QueryContext(ctx context.Context, text string, args []driver.NamedValue) (driver.Rows, error) {
	return c.query(ctx, text, args)
}

// scriptedConnector makes the fake usable through sql.OpenDB.
type scriptedConnector struct{ conn *scriptedConn }

var (
	_ driver.Connector = scriptedConnector{}
	_ driver.Driver    = scriptedConnector{}
)

func (s scriptedConnector) Connect(context.Context) (driver.Conn, error) { return s.conn, nil }
func (s scriptedConnector) Driver() driver.Driver                        { return s }
func (s scriptedConnector) Open(string) (driver.Conn, error)             { return s.conn, nil }

// openHarness creates a caller-owned test pool.
func openHarness(t *testing.T, conn *scriptedConn) sqlcheck.StaticDB {
	t.Helper()
	db := sql.OpenDB(scriptedConnector{conn: conn})
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return sqlcheck.StaticDB{DB: db}
}

// resultRows serves a queue of driver values followed by EOF or an iteration error.
type resultRows struct {
	columns []string
	data    [][]driver.Value
	nextErr error
	close   func() error
}

var _ driver.Rows = (*resultRows)(nil)

func (r *resultRows) Columns() []string { return r.columns }
func (r *resultRows) Close() error {
	if r.close == nil {
		return nil
	}
	return r.close()
}

func (r *resultRows) Next(dest []driver.Value) error {
	if len(r.data) == 0 {
		if r.nextErr != nil {
			return r.nextErr
		}
		return io.EOF
	}
	copy(dest, r.data[0])
	r.data = r.data[1:]
	return nil
}

// failedScanRows uses the Go 1.27 driver scan hook to surface a real sql.Rows.Scan failure.
type failedScanRows struct {
	*resultRows
	scanErr error
}

var (
	_ driver.Rows              = (*failedScanRows)(nil)
	_ driver.RowsColumnScanner = (*failedScanRows)(nil)
)

func (*failedScanRows) NextRow() error                                  { return nil }
func (r *failedScanRows) ScanColumn(driver.ScanContext, int, any) error { return r.scanErr }

// releaseHarness supplies per-operation acquisition instead of a static pool.
type releaseHarness struct {
	acquire func(context.Context) (*sql.DB, func() error, error)
}

func (h releaseHarness) AcquireSQLDB(ctx context.Context) (*sql.DB, func() error, error) {
	return h.acquire(ctx)
}
