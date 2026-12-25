package httpkit

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// streamsProvider supplies case-owned named SSE state.
type streamsProvider interface{ HTTPSSEStreams() *SSEStreams }

// SSEStreams owns named live streams for a single test case.
type SSEStreams struct {
	// lifetime outlives individual step invocations.
	lifetime context.Context
	// mu protects the name-to-instance mapping.
	mu sync.Mutex
	// streams holds the current stream generation for each occupied name.
	streams map[string]*sseStream
}

// NewSSEStreams binds stream requests and final cleanup to the case's lifetime.
func NewSSEStreams(t *testing.T) *SSEStreams {
	t.Helper()
	streams := &SSEStreams{lifetime: t.Context(), mu: sync.Mutex{}, streams: make(map[string]*sseStream)}
	t.Cleanup(func() {
		if err := streams.closeAll(); err != nil {
			t.Errorf("close SSE streams: %v", err)
		}
	})
	return streams
}

// validateStreamName rejects blank selectors without changing case-local names.
func validateStreamName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("SSE stream name is required")
	}
	return nil
}

// reserve claims a decoded name before any handshake I/O.
func (s *SSEStreams) reserve(name string) (*sseStream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.lifetime.Err(); err != nil {
		return nil, err
	}
	if _, exists := s.streams[name]; exists {
		return nil, fmt.Errorf("SSE stream %q is already open", name)
	}
	stream := newSSEStream(s.lifetime)
	s.streams[name] = stream
	return stream, nil
}

// get resolves the current stream instance without holding locks during I/O.
func (s *SSEStreams) get(name string) (*sseStream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stream := s.streams[name]; stream != nil && stream.ctx.Err() == nil {
		return stream, nil
	}
	return nil, fmt.Errorf("SSE stream %q is missing or closed", name)
}

// retire removes only this instance, never a replacement of the same name.
func (s *SSEStreams) retire(name string, stream *sseStream) error {
	s.mu.Lock()
	if s.streams[name] == stream {
		delete(s.streams, name)
	}
	s.mu.Unlock()
	return stream.close()
}

// closeNamed detaches the current stream and idempotently releases its resources.
func (s *SSEStreams) closeNamed(name string) error {
	s.mu.Lock()
	stream := s.streams[name]
	delete(s.streams, name)
	s.mu.Unlock()
	if stream == nil {
		return nil
	}
	return stream.close()
}

// closeAll closes the remaining streams after the case context is canceled.
func (s *SSEStreams) closeAll() error {
	s.mu.Lock()
	streams := s.streams
	s.streams = nil
	s.mu.Unlock()
	var err error
	for _, stream := range streams {
		err = errors.Join(err, stream.close())
	}
	return err
}

// resolveStreams verifies live capability and case state without resolving a URL for read or close.
func (c config) resolveStreams(harness any) (*SSEStreams, error) {
	_, liveCapable := harness.(baseURLProvider)
	if !liveCapable || c.mode == inProcess {
		return nil, errors.New("SSE requires live transport (HTTPBaseURL)")
	}
	if _, err := selectTransportMode(harness, c.mode); err != nil {
		return nil, err
	}
	provider, ok := harness.(streamsProvider)
	if !ok {
		return nil, errors.New("SSE requires HTTPSSEStreams() *httpkit.SSEStreams")
	}
	streams := provider.HTTPSSEStreams()
	if streams == nil || streams.lifetime == nil {
		return nil, errors.New("HTTPSSEStreams must supply streams created with NewSSEStreams")
	}
	return streams, nil
}

// sseStream owns one request and body, independent of any name reused later.
type sseStream struct {
	// ctx belongs to the case and may be canceled by a failing operation.
	ctx context.Context
	// cancel interrupts HTTP I/O for this instance only.
	cancel context.CancelFunc
	// mu protects body installation and exclusive parser access.
	mu sync.Mutex
	// body is the owned response body, detached when closing the stream.
	body io.ReadCloser
	// parser reads SSE frames from the body.
	parser *eventParser
	// release disposes of a transport cloned for this stream, if any.
	release func()
	// reading prevents concurrent operations from advancing the same parser.
	reading bool
}

// newSSEStream creates the case-scoped request context.
func newSSEStream(parent context.Context) *sseStream {
	ctx, cancel := context.WithCancel(parent)
	return &sseStream{ctx: ctx, cancel: cancel, mu: sync.Mutex{}, body: nil, parser: nil, release: nil, reading: false}
}

// install transfers response ownership after a successful handshake.
func (s *sseStream) install(resp *http.Response, release func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}
	s.body = resp.Body
	s.parser = &eventParser{reader: bufio.NewReader(resp.Body), lastID: "", skipLF: false, started: false}
	s.release = release
	return nil
}

// acquireReader gives a single operation access to the stream parser.
func (s *sseStream) acquireReader() (*eventParser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	if s.parser == nil {
		return nil, errors.New("SSE handshake is not complete")
	}
	if s.reading {
		return nil, errors.New("SSE stream already has an active reader")
	}
	s.reading = true
	return s.parser, nil
}

// releaseReader ends an exclusive read operation.
func (s *sseStream) releaseReader() { s.mu.Lock(); s.reading = false; s.mu.Unlock() }

// close cancels the request before closing its detached body, so blocked reads can exit.
func (s *sseStream) close() error {
	s.mu.Lock()
	s.cancel()
	body, release := s.body, s.release
	s.body, s.release = nil, nil
	s.mu.Unlock()
	if release != nil {
		defer release()
	}
	if body != nil {
		return closeResponseBody(body)
	}
	return nil
}

// operationGuard transfers expiration from an operation to this stream, but only until completion wins.
type operationGuard struct {
	// mu serializes completion and expiration.
	mu sync.Mutex
	// active is cleared by completion before an expired callback can run late.
	active bool
	// stop unregisters the operation's context callback.
	stop func() bool
}

// guardOperation cancels only the supplied stream instance on an operation deadline.
func guardOperation(ctx context.Context, s *sseStream) *operationGuard {
	guard := &operationGuard{mu: sync.Mutex{}, active: true, stop: nil}
	guard.stop = context.AfterFunc(ctx, func() {
		guard.mu.Lock()
		defer guard.mu.Unlock()
		if guard.active {
			s.cancel()
		}
	})
	return guard
}

// finish decides whether completion or the operation context won under the callback lock.
func (g *operationGuard) finish(ctx context.Context, s *sseStream) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	stopped := g.stop()
	g.active = false
	if stopped {
		return nil
	}
	// The context expired even if its callback has not acquired the lock yet.
	s.cancel()
	return ctx.Err()
}
