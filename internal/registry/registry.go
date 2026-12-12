package registry

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

type Registry[Factory any] struct {
	table     string
	kind      string
	factories map[string]Factory
}

func New[Factory any](table, kind string) *Registry[Factory] {
	return &Registry[Factory]{table: table, kind: kind, factories: map[string]Factory{}}
}

func (registry *Registry[Factory]) Register(name string, factory Factory) {
	if _, taken := registry.factories[name]; taken {
		panic(fmt.Sprintf("%s %q is registered twice", registry.kind, name))
	}
	registry.factories[name] = factory
}

func (registry *Registry[Factory]) Unregister(name string) {
	delete(registry.factories, name)
}

func (registry *Registry[Factory]) Lookup(name string) (Factory, error) {
	factory, known := registry.factories[name]
	if !known {
		return factory, fmt.Errorf(
			"[%s] provider %q is not supported; supported providers: %s",
			registry.table, name, strings.Join(slices.Sorted(maps.Keys(registry.factories)), ", "),
		)
	}
	return factory, nil
}
