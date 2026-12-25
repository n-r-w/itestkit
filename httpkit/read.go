package httpkit

import (
	"context"
	"encoding/json/jsontext"
	"errors"

	"github.com/n-r-w/itestkit/v2"
)

// readSSERequest contains a validated event selection and read policy.
type readSSERequest struct {
	// name selects the case stream.
	name string
	// filter selects events to collect.
	filter eventFilter
	// policy controls count and accepted termination.
	policy readPolicy
	// timeoutMS overrides the read deadline.
	timeoutMS int
}

// UnmarshalJSON validates the selection before the stream is looked up.
func (r *readSSERequest) UnmarshalJSON(raw []byte) error {
	var spec struct {
		// Name selects the case stream.
		Name string `json:"name"`
		// Count is the number of matching events to collect.
		Count int `json:"count"`
		// Event optionally selects an event type.
		Event string `json:"event"`
		// Match optionally requires a partial data match.
		Match jsontext.Value `json:"match"`
		// DataFormat selects JSON or literal text.
		DataFormat string `json:"data_format"`
		// AllowEOF permits an early clean EOF.
		AllowEOF bool `json:"allow_eof"`
		// AllowTruncation permits discarding an incomplete frame.
		AllowTruncation bool `json:"allow_truncation"`
		// TimeoutMS overrides the read deadline.
		TimeoutMS int `json:"timeout_ms"`
	}
	if err := itestkit.DecodeStrictJSON(jsontext.Value(raw), &spec); err != nil {
		return err
	}
	if err := validateStreamName(spec.Name); err != nil {
		return err
	}
	if spec.Count <= 0 {
		return errors.New("SSE count must be positive")
	}
	if err := validateTimeout(spec.TimeoutMS); err != nil {
		return err
	}
	filter, err := newEventFilter(spec.Event, spec.DataFormat, spec.Match)
	if err != nil {
		return err
	}
	*r = readSSERequest{name: spec.Name, filter: filter, timeoutMS: spec.TimeoutMS,
		policy: readPolicy{count: spec.Count, allowEOF: spec.AllowEOF, allowTruncation: spec.AllowTruncation}}
	return nil
}

// readSSE reads only matching events from the current stream instance.
func (c config) readSSE(ctx context.Context, harness any, spec readSSERequest) ([]SSEEvent, error) {
	streams, err := c.resolveStreams(harness)
	if err != nil {
		return nil, err
	}
	stream, err := streams.get(spec.name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout(spec.timeoutMS, c.timeout))
	defer cancel()
	return streams.read(ctx, spec.name, stream, spec.policy, spec.filter)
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

// UnmarshalJSON requires a name before any stream state is consulted.
func (r *closeSSERequest) UnmarshalJSON(raw []byte) error {
	type fixture closeSSERequest
	var spec fixture
	if err := itestkit.DecodeStrictJSON(jsontext.Value(raw), &spec); err != nil {
		return err
	}
	if err := validateStreamName(spec.Name); err != nil {
		return err
	}
	*r = closeSSERequest(spec)
	return nil
}

// closeSSE releases a named stream, including one still opening or reading.
func (c config) closeSSE(_ context.Context, harness any, spec closeSSERequest) (streamResult, error) {
	streams, err := c.resolveStreams(harness)
	if err != nil {
		return streamResult{}, err
	}
	if closeErr := streams.closeNamed(spec.Name); closeErr != nil {
		return streamResult{}, closeErr
	}
	return streamResult(spec), nil
}
