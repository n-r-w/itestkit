package sqlcheck

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/n-r-w/itestkit/v2"
)

const (
	// rowsFormat projects each row as an object keyed by column name.
	rowsFormat = "rows"
	// columnFormat projects one column as an ordered array of values.
	columnFormat = "column"
)

// queryRequest holds a validated statement and its result shape.
type queryRequest struct {
	// statement contains the SQL text and its driver-ready parameters.
	statement
	// Format selects rows or a single column.
	Format string
}

// UnmarshalJSON validates the fixture's output shape and prepares its statement.
func (r *queryRequest) UnmarshalJSON(raw []byte) error {
	var fields struct {
		// statementFields contains the flat statement and arguments.
		statementFields `json:",inline"`
		// Format distinguishes an omitted format from an explicit value.
		Format jsontext.Value `json:"format"`
	}
	if err := itestkit.DecodeStrictJSON(raw, &fields); err != nil {
		return err
	}
	format := rowsFormat
	if len(fields.Format) != 0 {
		if err := itestkit.DecodeStrictJSON(fields.Format, &format); err != nil {
			return fmt.Errorf("SQL query format: %w", err)
		}
		if format != rowsFormat && format != columnFormat {
			return fmt.Errorf("unsupported SQL query format %q; use rows or column", format)
		}
	}
	stmt, err := fields.prepare()
	if err != nil {
		return err
	}
	*r = queryRequest{statement: stmt, Format: format}
	return nil
}

// querySQL returns the requested projection of a result set.
func querySQL[C any](ctx context.Context, harness C, req queryRequest) (_ map[string]any, err error) {
	db, release, err := acquireDB(ctx, harness)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, releaseDB(release)) }()

	rows, err := db.QueryContext(ctx, req.SQL, req.Args...)
	if err != nil {
		return nil, fmt.Errorf("query SQL: %w", err)
	}
	// Next can close rows implicitly and report its close error via Err. Still
	// check Err and explicitly close before releasing, including on early exits.
	defer func() {
		err = errors.Join(err, rows.Err(), rows.Close())
	}()

	return readRows(rows, req.Format == columnFormat)
}

// readRows validates column metadata and accumulates the chosen result shape.
func readRows(rows *sql.Rows, columnOnly bool) (map[string]any, error) {
	columns, columnsErr := rows.Columns()
	if columnsErr != nil {
		return nil, fmt.Errorf("read SQL columns: %w", columnsErr)
	}
	if err := validateColumns(columns, columnOnly); err != nil {
		return nil, err
	}

	cells := make([]any, len(columns))
	dest := make([]any, len(columns))
	for i := range cells {
		dest[i] = &cells[i]
	}
	objects := make([]map[string]any, 0)
	values := make([]any, 0)
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("scan SQL row: %w", err)
		}
		if err := normalizeRow(columns, cells); err != nil {
			return nil, err
		}
		if columnOnly {
			values = append(values, cells[0])
		} else {
			object := make(map[string]any, len(columns))
			for i, name := range columns {
				object[name] = cells[i]
			}
			objects = append(objects, object)
		}
	}
	if columnOnly {
		return map[string]any{"values": values}, nil
	}
	return map[string]any{"rows": objects}, nil
}

// validateColumns rejects result sets that cannot be represented without information loss.
func validateColumns(columns []string, columnOnly bool) error {
	if columnOnly {
		if len(columns) != 1 {
			return fmt.Errorf("SQL column format requires exactly one column, got %d", len(columns))
		}
		return nil
	}
	seen := make(map[string]struct{}, len(columns))
	for _, name := range columns {
		if _, ok := seen[name]; ok {
			return fmt.Errorf("duplicate SQL column %q; use distinct SQL aliases", name)
		}
		seen[name] = struct{}{}
	}
	return nil
}

// normalizeRow converts the scanned cells in place before they leave the driver boundary.
func normalizeRow(columns []string, cells []any) error {
	for i, cell := range cells {
		value, err := normalizeCell(cell)
		if err != nil {
			return fmt.Errorf("SQL column %q: %w", columns[i], err)
		}
		cells[i] = value
	}
	return nil
}
