package itestkit

import (
	"fmt"
	"maps"
	"slices"
	"sort"
)

// composedRegistry delegates lookups to an ordered list of registries.
type composedRegistry[C any] struct {
	registries []HandlerRegistry[C]
	// owners maps each advertised name to its sole declaring registry.
	owners map[string]HandlerRegistry[C]
}

// composedRegistryCheck verifies the composed registry implements HandlerRegistry.
var _ HandlerRegistry[any] = composedRegistry[any]{}

// ComposeRegistries joins registries without permitting duplicate advertised names.
func ComposeRegistries[C any](registries ...HandlerRegistry[C]) (HandlerRegistry[C], error) {
	owners := make(map[string]HandlerRegistry[C])
	for _, registry := range registries {
		for _, name := range registry.Supported() {
			if _, duplicate := owners[name]; duplicate {
				return nil, fmt.Errorf("duplicate handler %q", name)
			}
			owners[name] = registry
		}
	}
	return composedRegistry[C]{registries: slices.Clone(registries), owners: owners}, nil
}

// Resolve uses the advertiser for known names and tries other names in caller order.
func (registry composedRegistry[C]) Resolve(name string) (Handler[C], error) {
	if owner, ok := registry.owners[name]; ok {
		return owner.Resolve(name)
	}
	for _, delegate := range registry.registries {
		handler, err := delegate.Resolve(name)
		if err == nil {
			return handler, nil
		}
	}
	return nil, fmt.Errorf("unsupported handler %q", name)
}

// Supported returns the sorted declared names.
func (registry composedRegistry[C]) Supported() []string {
	return slices.Sorted(maps.Keys(registry.owners))
}

// MapRegistry stores step handlers and implements HandlerRegistry.
type MapRegistry[C any] struct {
	// handlers holds the registry's private copy of the named handlers.
	handlers map[string]Handler[C]
}

// compileTimeMapRegistryCheck verifies the HandlerRegistry implementation.
var _ HandlerRegistry[any] = (*MapRegistry[any])(nil)

// NewMapRegistry creates a map-based handler registry with protective copying.
func NewMapRegistry[C any](handlers map[string]Handler[C]) MapRegistry[C] {
	copiedHandlers := make(map[string]Handler[C], len(handlers))
	maps.Copy(copiedHandlers, handlers)

	return MapRegistry[C]{
		handlers: copiedHandlers,
	}
}

// Resolve returns a handler by name.
func (registry MapRegistry[C]) Resolve(name string) (Handler[C], error) {
	handler, exists := registry.handlers[name]
	if !exists {
		return nil, fmt.Errorf("unsupported handler %q", name)
	}

	return handler, nil
}

// Supported returns a sorted list of supported handlers.
func (registry MapRegistry[C]) Supported() []string {
	names := make([]string, 0, len(registry.handlers))
	for name := range registry.handlers {
		names = append(names, name)
	}
	sort.Strings(names)

	return names
}
