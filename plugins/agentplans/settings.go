package agentplans

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ghmeier/pr-tui/internal/config"
)

const defaultProviderName = "github"

// checkout is one configured local repository.
type checkout struct {
	// name is the base name of the directory, which is how the repository is told apart in the
	// filter and matched to pull requests.
	name string
	path string
	// types is shared by every copy of the checkout. Without it the types are read on every load.
	types *typesCache
	// recent is shared by every copy of the checkout, like types.
	recent *recentDocs
}

type settings struct {
	checkouts []checkout
	// editor opens a document's file. It is set once during setup and not changed after.
	editor config.Editor
	// providerName says where account names come from.
	providerName string
	// logins is set once during setup. Without it documents show their git author's name.
	logins *loginResolver
}

// loadSettings reads the [agent_plans] table.
func loadSettings(decodeSection func(name string, target any) error, resolvePath func(path string) (string, error)) (settings, error) {
	var section struct {
		Repositories []string `toml:"repositories"`
		Provider     string   `toml:"provider"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return settings{}, err
	}
	if len(section.Repositories) == 0 {
		return settings{}, fmt.Errorf("[%s] repositories must list at least one local checkout", pluginName)
	}
	loaded := settings{providerName: cmp.Or(section.Provider, defaultProviderName)}
	for _, configured := range section.Repositories {
		path, err := resolvePath(configured)
		if err != nil {
			return settings{}, fmt.Errorf("[%s] repositories: cannot resolve %q: %w", pluginName, configured, err)
		}
		if _, err := os.Stat(filepath.Join(path, ".apl")); err != nil {
			return settings{}, fmt.Errorf("[%s] repositories: %q has no .apl directory (%v)", pluginName, configured, err)
		}
		name := filepath.Base(path)
		for _, earlier := range loaded.checkouts {
			if earlier.name == name {
				return settings{}, fmt.Errorf("[%s] repositories: %q and %q are both named %q, and the name is how a repository is told apart", pluginName, earlier.path, path, name)
			}
		}
		loaded.checkouts = append(loaded.checkouts, checkout{name: name, path: path, types: &typesCache{}, recent: &recentDocs{}})
	}
	return loaded, nil
}

// checkoutNamed finds the configured checkout that a row's repository names.
func (settings settings) checkoutNamed(name string) (checkout, bool) {
	for _, candidate := range settings.checkouts {
		if candidate.name == name {
			return candidate, true
		}
	}
	return checkout{}, false
}
