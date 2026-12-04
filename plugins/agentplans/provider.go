package agentplans

import "github.com/ghmeier/pr-tui/internal/registry"

// Provider names the people who wrote documents with their accounts on the forge that hosts the
// docs branch. It may block on the network.
type Provider interface {
	// Logins maps commit author emails to account names, looking each email up through the commit
	// given for it, in the git checkout at directory. An email the forge cannot match is absent
	// and is not an error. When a lookup fails, the accounts that were found are still returned
	// beside the error, and the emails that are absent might still be matchable later.
	Logins(directory string, commitByEmail map[string]string) (map[string]string, error)
}

// ProviderFactory makes a provider. A provider reads nothing from the configuration file: the
// login of the tool it calls is its credential.
type ProviderFactory func() (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "agent plans provider")

// RegisterProvider makes a provider selectable by the name used in the configuration file.
// Providers call it from init, so a program gets the providers it imports.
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
