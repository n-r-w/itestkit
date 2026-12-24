package httpkit

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/n-r-w/itestkit/v2"
)

// SSE output formats and the default event type.
const (
	eventStreamMediaType = "text/event-stream"
	eventFormatJSON      = "json"
	eventFormatText      = "text"
	defaultEventName     = "message"
)

// Frame termination markers distinguish clean and incomplete stream endings from decoding failures.
var (
	errEndOfStream    = fmt.Errorf("end of SSE stream: %w", io.EOF)
	errTruncatedFrame = errors.New("truncated SSE frame")
)

// SSEEvent is a dispatched event that satisfied the requested filters.
type SSEEvent struct {
	// Event is the event type, defaulting to message when no type was supplied.
	Event string `json:"event"`
	// ID is the last event identifier, when non-empty.
	ID string `json:"id,omitzero"`
	// Data is the decoded JSON value or literal text.
	Data any `json:"data"`
}

// eventFrame holds parsed fields until the blank-line dispatch separator.
type eventFrame struct {
	// name is the current event type.
	name string
	// data stores data lines before they are joined.
	data []string
	// id is the most recently supplied event ID.
	id string
}

// eventParser reads SSE lines and retains framing state between operations.
type eventParser struct {
	reader *bufio.Reader
	// lastID persists across frames until an id field changes it.
	lastID string
	// skipLF records a CR terminator that may be followed by LF.
	skipLF bool
	// started records whether the first-line BOM has been handled.
	started bool
}

// nextFrame reads past comments and non-dispatching frames.
func (p *eventParser) nextFrame() (eventFrame, error) {
	frame := eventFrame{name: "", data: nil, id: ""}
	pending := false
	for {
		line, err := p.readLine()
		if err != nil {
			// Only the reader's bare EOF marks the end of framing.
			if err == io.EOF { //nolint:errorlint // A wrapped I/O failure is not a clean end.
				if pending || line != "" {
					return eventFrame{}, errTruncatedFrame
				}
				return eventFrame{}, errEndOfStream
			}
			return eventFrame{}, err
		}
		if !p.started {
			line = strings.TrimPrefix(line, "\ufeff")
			p.started = true
		}
		if line == "" {
			if len(frame.data) > 0 {
				frame.id = p.lastID
				if frame.name == "" {
					frame.name = defaultEventName
				}
				return frame, nil
			}
			frame.name = ""
			pending = false
			continue
		}
		if line[0] == ':' {
			continue
		}
		pending = true
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			frame.name = value
		case "data":
			frame.data = append(frame.data, value)
		case "id":
			if !strings.ContainsRune(value, 0) {
				p.lastID = value
			}
		}
	}
}

// readLine supports LF, CRLF and CR without waiting for a byte after a terminator.
func (p *eventParser) readLine() (string, error) {
	var line strings.Builder
	for {
		b, err := p.reader.ReadByte()
		if err != nil {
			return line.String(), err
		}
		if p.skipLF {
			p.skipLF = false
			if b == '\n' {
				continue
			}
		}
		switch b {
		case '\n':
			return line.String(), nil
		case '\r':
			p.skipLF = true
			return line.String(), nil
		default:
			line.WriteByte(b)
		}
	}
}

// eventFilter holds a validated event name, representation and partial matcher.
type eventFilter struct {
	// name is empty when every event type is eligible.
	name string
	// format determines JSON versus literal text decoding.
	format string
	// expected is the lossless fixture tree when match is set.
	expected any
	// match distinguishes an omitted expectation from explicit null.
	match bool
}

// newEventFilter validates matcher definitions before consuming stream frames.
func newEventFilter(name, format string, raw []byte) (eventFilter, error) {
	if format == "" {
		format = eventFormatJSON
	}
	if format != eventFormatJSON && format != eventFormatText {
		return eventFilter{}, fmt.Errorf("invalid SSE data_format %q", format)
	}
	filter := eventFilter{name: name, format: format, expected: nil, match: len(raw) > 0}
	if filter.match {
		var err error
		filter.expected, err = decodeExpectation(raw, itestkit.MatchModePartial)
		if err != nil {
			return eventFilter{}, fmt.Errorf("invalid SSE event match: %w", err)
		}
	}
	return filter, nil
}

// next reads and decodes the next frame satisfying the filters.
func (f eventFilter) next(parser *eventParser) (SSEEvent, error) {
	for {
		frame, err := parser.nextFrame()
		if err != nil {
			return SSEEvent{}, err
		}
		if f.name != "" && f.name != frame.name {
			continue
		}
		text := strings.Join(frame.data, "\n")
		var data any = text
		if f.format == eventFormatJSON {
			data, err = itestkit.DecodeExpectedJSON([]byte(text))
			if err != nil {
				return SSEEvent{}, fmt.Errorf("decode SSE event data: %w", err)
			}
		}
		if f.match && itestkit.MatchExpectedJSON(f.expected, data, itestkit.MatchModePartial) != nil {
			continue
		}
		return SSEEvent{Event: frame.name, ID: frame.id, Data: data}, nil
	}
}
