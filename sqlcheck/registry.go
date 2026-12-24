// Package sqlcheck provides context-bound, autocommit SQL handlers for itestkit.
package sqlcheck

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/n-r-w/itestkit/v2"
)

// dbProvider supplies a database and an optional per-invocation release function.
type dbProvider interface {
	AcquireSQLDB(ctx context.Context) (db *sql.DB, release func() error, err error)
}

// StaticDB lets a harness share a caller-owned database pool across invocations.
type StaticDB struct {
	// DB is the database pool; the caller owns its lifetime.
	DB *sql.DB
}

// staticDBProviderCheck verifies that StaticDB satisfies the harness contract.
var _ dbProvider = StaticDB{}

// AcquireSQLDB returns the shared pool without transferring ownership.
func (s StaticDB) AcquireSQLDB(context.Context) (*sql.DB, func() error, error) {
	return s.DB, nil, nil
}

// NewRegistry provides the ExecSQL and QuerySQL handlers for harnesses that supply a database.
func NewRegistry[C any]() itestkit.MapRegistry[C] {
	return itestkit.NewMapRegistry(map[string]itestkit.Handler[C]{
		"ExecSQL":  itestkit.JSONHandler(execSQL[C]),
		"QuerySQL": itestkit.JSONHandler(querySQL[C]),
	})
}

// acquireDB resolves the private harness contract and leases a database for one operation.
func acquireDB[C any](ctx context.Context, harness C) (*sql.DB, func() error, error) {
	provider, ok := any(harness).(dbProvider)
	if !ok {
		return nil, nil, fmt.Errorf("SQL harness %T must implement AcquireSQLDB", harness)
	}
	db, release, err := provider.AcquireSQLDB(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("acquire SQL database: %w", err)
	}
	if db == nil {
		return nil, nil, errors.Join(errors.New("AcquireSQLDB returned a nil database"), releaseDB(release))
	}
	return db, release, nil
}

// releaseDB invokes the optional per-operation release callback.
func releaseDB(release func() error) error {
	if release == nil {
		return nil
	}
	if err := release(); err != nil {
		return fmt.Errorf("release SQL database: %w", err)
	}
	return nil
}
