package watcher

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Provider is the agent that does the watching. It may block.
type Provider interface {
	// Wake runs one turn with the prompt, continuing the conversation of the earlier turns of this
	// run of prs, and returns what the agent said. It blocks.
	Wake(prompt string) (string, error)
}

// ProviderSettings are what a provider needs from the plugin.
type ProviderSettings struct {
	// Model is the model that runs the turns.
	Model string
	// Effort is how hard the model thinks, or empty to leave it to the provider.
	Effort string
	// Instructions returns the full text to add to the agent's system prompt: the watcher's own
	// instructions followed by the person's. A provider calls it at the start of every turn, so an
	// edit to the person's instructions file applies to the next turn, and a turn fails when it
	// returns an error.
	Instructions func() (string, error)
	// ToolServerURL is where prs serves its tools, which are all the agent may use.
	ToolServerURL string
}

// ProviderFactory makes a provider. A provider reads nothing else from the configuration file:
// the login of the tool it calls is its credential.
type ProviderFactory func(settings ProviderSettings) (Provider, error)

var providerFactories = map[string]ProviderFactory{}

// RegisterProvider makes a provider selectable by the name used in the configuration file.
// Providers call it from init, so a program gets the providers it imports.
func RegisterProvider(name string, factory ProviderFactory) {
	if _, taken := providerFactories[name]; taken {
		panic(fmt.Sprintf("watcher provider %q is registered twice", name))
	}
	providerFactories[name] = factory
}

func providerNames() []string {
	return slices.Sorted(maps.Keys(providerFactories))
}

func newProvider(name string, settings ProviderSettings) (Provider, error) {
	factory, known := providerFactories[name]
	if !known {
		return nil, fmt.Errorf(
			"[%s] provider %q is not supported; supported providers: %s", pluginName, name, strings.Join(providerNames(), ", "),
		)
	}
	return factory(settings)
}
