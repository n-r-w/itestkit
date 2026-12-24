package sqlcheck

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
)

// statement describes SQL text and its positional parameters.
type statement struct {
	// SQL is the statement to execute.
	SQL string `json:"sql"`
	// Args holds positional JSON values without rounding numeric tokens.
	Args []jsontext.Value `json:"args"`
}

// execResponse reports optional driver execution metadata.
type execResponse struct {
	// RowsAffected is absent when the driver does not provide it.
	RowsAffected *int64 `json:"rows_affected,omitzero"`
}

// execSQL executes a single statement without returning rows.
func execSQL[C any](ctx context.Context, harness C, req statement) (_ execResponse, err error) {
	args, err := convertArgs(req.Args)
	if err != nil {
		return execResponse{}, err
	}
	db, release, err := acquireDB(ctx, harness)
	if err != nil {
		return execResponse{}, err
	}
	defer func() { err = errors.Join(err, releaseDB(release)) }()

	result, err := db.ExecContext(ctx, req.SQL, args...)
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
