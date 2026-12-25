package httpmock

import (
	"maps"

	"github.com/n-r-w/itestkit/v2"
)

// NewRegistry returns a registry with preset HTTP mock handlers and custom handlers.
//
// Custom handler names must be distinct from each other and the preset names.
func NewRegistry[C any](customHandlers ...map[string]itestkit.Handler[C]) (itestkit.MapRegistry[C], error) {
	handlers := map[string]itestkit.Handler[C]{
		PlanHTTPCallsHandlerName:   PlanHTTPCallsHandler[C]{},
		AwaitHTTPCallsHandlerName:  AwaitHTTPCallsHandler[C]{},
		VerifyHTTPCallsHandlerName: VerifyHTTPCallsHandler[C]{},
	}
	preset := itestkit.NewMapRegistry(handlers)
	if len(customHandlers) == 0 {
		return preset, nil
	}

	registries := make([]itestkit.HandlerRegistry[C], 0, len(customHandlers)+1)
	registries = append(registries, preset)
	for _, custom := range customHandlers {
		registries = append(registries, itestkit.NewMapRegistry(custom))
	}
	// Use the core collision check before merging the static entries.
	if _, err := itestkit.ComposeRegistries(registries...); err != nil {
		return itestkit.MapRegistry[C]{}, err
	}
	for _, custom := range customHandlers {
		maps.Copy(handlers, custom)
	}
	return itestkit.NewMapRegistry(handlers), nil
}
