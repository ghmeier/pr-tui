package agentsessions

import "github.com/ghmeier/pr-tui/internal/registry"

// Provider is where sessions come from, and how a message reaches one. Both may block.
type Provider interface {
	// Sessions lists the live sessions with what each one has mentioned.
	Sessions() ([]Session, error)
	// Send delivers the message to the session, and fails when it cannot say it was delivered.
	Send(session Session, message string) error
	// StartCommand is the command line that starts an interactive session with the name and the
	// first prompt, to run in a new terminal window.
	StartCommand(name, prompt string) []string
}

// ProviderSettings are the plugin settings that a provider needs.
type ProviderSettings struct {
	// RelayModel is the model that relays a message, for a provider that needs one.
	RelayModel string
	// ToolServerURL is where prs serves its tools, or empty when [mcp] address is not set.
	ToolServerURL string
}

// ProviderFactory makes a provider. A provider reads nothing else from the configuration file:
// the login of the tool it calls is its credential.
type ProviderFactory func(settings ProviderSettings) (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "agent session provider")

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
