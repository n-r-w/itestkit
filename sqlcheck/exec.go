package sqlcheck

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"

	"github.com/n-r-w/itestkit/v2"
)

// statement contains validated SQL and driver-ready parameters.
type statement struct {
	// SQL is the original, non-blank statement text.
	SQL string
	// Args holds positional database/sql parameter values.
	Args []any
}

// statementFields is the flat fixture shape shared by execution and query requests.
type statementFields struct {
	// SQL is the statement to execute.
	SQL string `json:"sql"`
	// Args preserves the difference between an omitted list and explicit null.
	Args jsontext.Value `json:"args"`
}

// prepare validates fixture input before a database can be acquired.
func (f statementFields) prepare() (statement, error) {
	if strings.TrimSpace(f.SQL) == "" {
		return statement{}, errors.New("sql must be a non-blank string")
	}
	var rawArgs []jsontext.Value
	if len(f.Args) > 0 {
		if f.Args.Kind() != jsontext.KindBeginArray {
			return statement{}, errors.New("args must be an array")
		}
		if err := itestkit.DecodeStrictJSON(f.Args, &rawArgs); err != nil {
			return statement{}, fmt.Errorf("decode args: %w", err)
		}
	}
	args, err := convertArgs(rawArgs)
	if err != nil {
		return statement{}, err
	}
	return statement{SQL: f.SQL, Args: args}, nil
}

// execRequest is the decoded request for a statement that does not return rows.
type execRequest statement

// UnmarshalJSON validates and prepares the fixture's statement during request decoding.
func (r *execRequest) UnmarshalJSON(raw []byte) error {
	var fields statementFields
	if err := itestkit.DecodeStrictJSON(raw, &fields); err != nil {
		return err
	}
	stmt, err := fields.prepare()
	if err != nil {
		return err
	}
	*r = execRequest(stmt)
	return nil
}

// execResponse reports optional driver execution metadata.
type execResponse struct {
	// RowsAffected is absent when the driver does not provide it.
	RowsAffected *int64 `json:"rows_affected,omitzero"`
}

// execSQL executes a single statement without returning rows.
func execSQL[C any](ctx context.Context, harness C, req execRequest) (_ execResponse, err error) {
	db, release, err := acquireDB(ctx, harness)
	if err != nil {
		return execResponse{}, err
	}
	defer func() { err = errors.Join(err, releaseDB(release)) }()

	result, err := db.ExecContext(ctx, req.SQL, req.Args...)
	if err != nil {
		return execResponse{}, fmt.Errorf("execute SQL: %w", err)
	}
	// database/sql offers no portable way to distinguish unsupported counts from other metadata errors.
	count, countErr := result.RowsAffected()
	if countErr != nil {
		return execResponse{}, nil
	}
	return execResponse{RowsAffected: &count}, nil
}
