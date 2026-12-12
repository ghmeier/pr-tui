package agentsessions

import "github.com/ghmeier/pr-tui/internal/registry"

type Provider interface {
	Sessions() ([]Session, error)
	Send(session Session, message string) error
	StartCommand(name, prompt string) []string
}

type ProviderSettings struct {
	RelayModel    string
	ToolServerURL string
}

type ProviderFactory func(settings ProviderSettings) (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "agent session provider")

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
