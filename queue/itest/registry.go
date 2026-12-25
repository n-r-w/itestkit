package itest

import (
	"maps"

	"github.com/n-r-w/itestkit/v2"
)

// NewOutboundRegistry provides the preset handlers for checking outbound messages.
func NewOutboundRegistry[C OutboundHarness]() itestkit.MapRegistry[C] {
	return itestkit.NewMapRegistry(outboundHandlers[C]())
}

// NewRegistry combines outbound presets and custom handlers, rejecting duplicate names.
func NewRegistry[C OutboundHarness](customHandlers map[string]itestkit.Handler[C]) (itestkit.MapRegistry[C], error) {
	handlers := outboundHandlers[C]()
	// Use the core collision check before merging the static entries.
	if _, err := itestkit.ComposeRegistries[C](itestkit.NewMapRegistry(handlers),
		itestkit.NewMapRegistry(customHandlers)); err != nil {
		return itestkit.MapRegistry[C]{}, err
	}
	maps.Copy(handlers, customHandlers)
	return itestkit.NewMapRegistry(handlers), nil
}

// outboundHandlers constructs the outbound preset entries.
func outboundHandlers[C OutboundHarness]() map[string]itestkit.Handler[C] {
	return map[string]itestkit.Handler[C]{
		PlanOutboundHandlerName:   PlanOutboundHandler[C]{},
		AwaitOutboundHandlerName:  AwaitOutboundHandler[C]{},
		VerifyOutboundHandlerName: VerifyOutboundHandler[C]{},
		CleanupBrokerHandlerName:  CleanupBrokerHandler[C]{},
	}
}
