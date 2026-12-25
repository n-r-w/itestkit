//go:build integration

// Package kafkaoutbound demonstrates a ready-to-use outbound Kafka preset for JSONC cases.
package kafkaoutbound

import (
	"fmt"
	"strings"
)

const (
	// outboundStatusOK indicates successful case execution.
	outboundStatusOK string = "OK"
	// outboundStatusError indicates expected failing case execution.
	outboundStatusError string = "ERROR"
)

// outboundStatusCodec normalizes and validates fixture string status codes.
type outboundStatusCodec struct{}

// Parse parses case status code string.
func (outboundStatusCodec) Parse(raw string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(raw))
	switch normalized {
	case outboundStatusOK:
		return outboundStatusOK, nil
	case outboundStatusError:
		return outboundStatusError, nil
	default:
		return outboundStatusError, fmt.Errorf("unsupported status %q", raw)
	}
}

// Success returns success status code.
func (outboundStatusCodec) Success() string {
	return outboundStatusOK
}

// outboundErrorInspector extracts code and message from runtime error.
type outboundErrorInspector struct{}

// FromError maps runtime error to ERROR status.
func (outboundErrorInspector) FromError(err error) (code, message string, ok bool) {
	if err == nil {
		return outboundStatusError, "", false
	}

	return outboundStatusError, err.Error(), true
}
