package itestkit

import "fmt"

// alwaysOK provides the default status parser and unclassified error inspector.
type alwaysOK struct{}

// alwaysOKChecks verify both default status contracts.
var (
	_ StatusCodec    = alwaysOK{}
	_ ErrorInspector = alwaysOK{}
)

// AlwaysOKStatus provides the default status parser and error inspector.
func AlwaysOKStatus() interface {
	StatusCodec
	ErrorInspector
} {
	return alwaysOK{}
}

// Parse accepts the only status supported by the default codec.
func (status alwaysOK) Parse(raw string) (string, error) {
	if raw != status.Success() {
		return "", fmt.Errorf("unsupported status %q (only %q is recognized)", raw, status.Success())
	}
	return raw, nil
}

// Success returns the default success code.
func (alwaysOK) Success() string { return "OK" }

// FromError does not classify transport errors.
func (alwaysOK) FromError(error) (code, message string, ok bool) { return "", "", false }
