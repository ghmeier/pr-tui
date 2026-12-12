package agentplans

import "github.com/ghmeier/pr-tui/internal/registry"

type Provider interface {
	Logins(directory string, commitByEmail map[string]string) (map[string]string, error)
}

type ProviderFactory func() (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "agent plans provider")

func RegisterProvider(name string, factory ProviderFactory) {
	providers.Register(name, factory)
}

func newProvider(name string) (Provider, error) {
	factory, err := providers.Lookup(name)
	if err != nil {
		return nil, err
	}
	return factory()
}
