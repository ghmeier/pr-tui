package watcher

import (
	"context"

	"github.com/ghmeier/pr-tui/internal/registry"
)

// Provider is the agent that does the watching. It may block.
type Provider interface {
	// Wake runs one turn with the prompt, continuing the conversation of the earlier turns of this
	// run of prs, and returns what the agent said and the tools it called. It blocks, and stops
	// the agent and returns when the context ends.
	Wake(ctx context.Context, prompt string) (Reply, error)
}

// Reply is what the agent said at the end of a turn and the tools it called on the way.
type Reply struct {
	Text string
	// ToolUses are in the order the agent called them.
	ToolUses []ToolUse
}

// ToolUse is one call of a prs tool.
type ToolUse struct {
	// Name is the tool's name as prs serves it, without any prefix the agent adds.
	Name string
	// Input is the arguments as compact JSON, or empty when there were none.
	Input string
	// Failed is set when the tool returned an error.
	Failed bool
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

var providers = registry.New[ProviderFactory](pluginName, "watcher provider")

// RegisterProvider makes a provider selectable by the name used in the configuration file.
// Providers call it from init, so a program gets the providers it imports.
func RegisterProvider(name string, factory ProviderFactory) {
	providers.Register(name, factory)
}

func newProvider(name string, settings ProviderSettings) (Provider, error) {
	factory, err := providers.Lookup(name)
	if err != nil {
		return nil, err
	}
	return factory(settings)
}
