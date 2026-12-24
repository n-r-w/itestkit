package itestkit

import "testing"

// noopLifecycle has no shared resources.
type noopLifecycle struct{}

// noopLifecycleCheck verifies the default lifecycle contract.
var _ SuiteLifecycle[struct{}] = noopLifecycle{}

// NoopLifecycle supplies a lifecycle for suites with per-case setup only.
func NoopLifecycle() SuiteLifecycle[struct{}] { return noopLifecycle{} }

// SetupSuite returns an empty suite context.
func (noopLifecycle) SetupSuite(*testing.T) (struct{}, error) { return struct{}{}, nil }

// TeardownSuite has no resources to release.
func (noopLifecycle) TeardownSuite(*testing.T, struct{}) error { return nil }
