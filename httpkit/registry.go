package httpkit

import (
	"context"
	"maps"

	"github.com/n-r-w/itestkit/v2"
)

const (
	// CallHTTPHandlerName identifies the HTTP call preset.
	CallHTTPHandlerName = "CallHTTP"
	// OpenSSEHandlerName identifies the stream-opening preset.
	OpenSSEHandlerName = "OpenSSE"
	// ReadSSEHandlerName identifies the stream-reading preset.
	ReadSSEHandlerName = "ReadSSE"
	// CloseSSEHandlerName identifies the stream-closing preset.
	CloseSSEHandlerName = "CloseSSE"
	// WaitForHTTPStateHandlerName identifies the event-driven state preset.
	WaitForHTTPStateHandlerName = "WaitForHTTPState"
)

// NewRegistry includes the HTTP and SSE presets and optional custom handlers.
func NewRegistry[C any](custom map[string]itestkit.Handler[C], options ...Option) itestkit.MapRegistry[C] {
	c := newConfig(options)
	handlers := map[string]itestkit.Handler[C]{
		CallHTTPHandlerName:         CallHandler[C]{config: c},
		OpenSSEHandlerName:          openSSEHandler[C]{Handler: bindHTTPPreset[C](c.openSSE)},
		ReadSSEHandlerName:          bindHTTPPreset[C](c.readSSE),
		CloseSSEHandlerName:         bindHTTPPreset[C](c.closeSSE),
		WaitForHTTPStateHandlerName: waitForHTTPStateHandler[C]{Handler: bindHTTPPreset[C](c.waitForHTTPState)},
	}
	maps.Copy(handlers, custom)
	return itestkit.NewMapRegistry(handlers)
}

// bindHTTPPreset keeps fixture decoding and response normalization with the core JSON adapter.
func bindHTTPPreset[C, Req, Resp any](fn func(context.Context, any, Req) (Resp, error)) itestkit.Handler[C] {
	return itestkit.JSONHandler(func(ctx context.Context, harness C, request Req) (Resp, error) {
		return fn(ctx, harness, request)
	})
}
