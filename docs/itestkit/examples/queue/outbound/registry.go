//go:build integration

package kafkaoutbound

import (
	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/queue/itest"
)

// newRegistry combines preset outbound handlers with domain action handler.
func newRegistry() (itestkit.HandlerRegistry[*outboundHarness], error) {
	custom := itestkit.NewMapRegistry(map[string]itestkit.Handler[*outboundHarness]{
		"SendOrderEvent": sendOrderEventHandler{},
	})
	return itestkit.ComposeRegistries(itest.NewOutboundRegistry[*outboundHarness](), custom)
}
