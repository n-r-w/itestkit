package httpkit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
)

// readSSERequest specifies how to consume events from an open stream.
type readSSERequest struct {
	// Name selects the case stream.
	Name string `json:"name"`
	// Count is the number of matching events to collect.
	Count int `json:"count"`
	// Event optionally selects an event type.
	Event string `json:"event"`
	// Match optionally requires a partial data match.
	Match jsontext.Value `json:"match"`
	// DataFormat selects JSON (default) or literal text.
	DataFormat string `json:"data_format"`
	// AllowEOF permits an early clean EOF.
	AllowEOF bool `json:"allow_eof"`
	// AllowTruncation permits an incomplete final frame to be discarded.
	AllowTruncation bool `json:"allow_truncation"`
	// TimeoutMS overrides the read deadline.
	TimeoutMS int `json:"timeout_ms"`
}

// readSSE validates the fixture and reads only matching events.
func (c config) readSSE(ctx context.Context, harness any, spec readSSERequest) ([]SSEEvent, error) {
	streams, err := c.resolveStreams(harness)
	if err != nil {
		return nil, err
	}
	if spec.Count <= 0 {
		return nil, errors.New("SSE count must be positive")
	}
	timeout, err := operationTimeout(spec.TimeoutMS, c.timeout)
	if err != nil {
		return nil, err
	}
	filter, err := newEventFilter(spec.Event, spec.DataFormat, spec.Match)
	if err != nil {
		return nil, err
	}
	stream, err := streams.get(spec.Name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	policy := readPolicy{count: spec.Count, allowEOF: spec.AllowEOF, allowTruncation: spec.AllowTruncation}
	return streams.read(ctx, spec.Name, stream, policy, filter)
}

// readPolicy specifies when a short read is an accepted result.
type readPolicy struct {
	// count is the requested number of matching events.
	count int
	// allowEOF permits clean termination before count.
	allowEOF bool
	// allowTruncation permits discarding an unfinished frame.
	allowTruncation bool
}

// accepts reports whether the framing error should be suppressed.
func (p readPolicy) accepts(err error) bool {
	return p.allowEOF && errors.Is(err, errEndOfStream) || p.allowTruncation && errors.Is(err, errTruncatedFrame)
}

// read collects frames under a single guard, retiring only the read stream on terminal errors.
func (s *SSEStreams) read(
	ctx context.Context, name string, stream *sseStream, policy readPolicy, filter eventFilter,
) ([]SSEEvent, error) {
	parser, err := stream.acquireReader()
	if err != nil {
		return nil, err
	}
	defer stream.releaseReader()
	guard := guardOperation(ctx, stream)
	events, readErr := collectEvents(parser, policy.count, filter)
	if expiry := guard.finish(ctx, stream); expiry != nil {
		readErr = expiry
	}
	if canceled := stream.ctx.Err(); canceled != nil && !errors.Is(readErr, context.DeadlineExceeded) {
		readErr = canceled
	}
	if readErr != nil {
		closeErr := s.retire(name, stream)
		if policy.accepts(readErr) {
			return events, closeErr
		}
		if closeErr != nil {
			readErr = errors.Join(readErr, closeErr)
		}
	}
	return events, readErr
}

// collectEvents returns completed matching frames even when the stream ends early.
func collectEvents(parser *eventParser, count int, filter eventFilter) ([]SSEEvent, error) {
	// Do not reserve an unbounded allocation from an unverified fixture count.
	const maxInitialEvents = 16
	events := make([]SSEEvent, 0, min(count, maxInitialEvents))
	for len(events) < count {
		event, err := filter.next(parser)
		if err != nil {
			return events, err
		}
		events = append(events, event)
	}
	return events, nil
}

// closeSSERequest selects a stream to close.
type closeSSERequest struct {
	// Name selects the case stream.
	Name string `json:"name"`
}

// closeSSE releases a named stream, including one still opening or reading.
func (c config) closeSSE(_ context.Context, harness any, spec closeSSERequest) (streamResult, error) {
	streams, err := c.resolveStreams(harness)
	if err != nil {
		return streamResult{}, err
	}
	if strings.TrimSpace(spec.Name) == "" {
		return streamResult{}, errors.New("SSE stream name is required")
	}
	if closeErr := streams.closeNamed(spec.Name); closeErr != nil {
		return streamResult{}, closeErr
	}
	return streamResult(spec), nil
}
