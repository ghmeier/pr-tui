// Package registry holds the providers that a plugin offers, by the name the configuration file uses.
package registry

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Registry holds the providers of one plugin, by the name the configuration file uses.
type Registry[Factory any] struct {
	table     string
	kind      string
	factories map[string]Factory
}

// New makes an empty registry. The table names the plugin's configuration table in errors, such
// as "pull_requests", and kind says what is registered in the panic for a repeated name, such as
// "pull request provider".
func New[Factory any](table, kind string) *Registry[Factory] {
	return &Registry[Factory]{table: table, kind: kind, factories: map[string]Factory{}}
}

// Register makes a provider selectable by name. Providers call it from init, so a program gets
// the providers it imports. It panics when the name is taken, because that is a mistake in the
// program, not in the configuration.
func (registry *Registry[Factory]) Register(name string, factory Factory) {
	if _, taken := registry.factories[name]; taken {
		panic(fmt.Sprintf("%s %q is registered twice", registry.kind, name))
	}
	registry.factories[name] = factory
}

// Unregister removes a provider so that a test can register a fake under the same name again.
func (registry *Registry[Factory]) Unregister(name string) {
	delete(registry.factories, name)
}

// Lookup returns the factory registered under the name, or an error that names the table and
// lists the supported providers.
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
