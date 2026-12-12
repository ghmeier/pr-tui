package agentplans

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ghmeier/pr-tui/internal/config"
)

const defaultProviderName = "github"

type checkout struct {
	name   string
	path   string
	types  *typesCache
	recent *recentDocs
}

type settings struct {
	checkouts    []checkout
	editor       config.Editor
	providerName string
	logins       *loginResolver
}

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

func (settings settings) checkoutNamed(name string) (checkout, bool) {
	for _, candidate := range settings.checkouts {
		if candidate.name == name {
			return candidate, true
		}
	}
	return checkout{}, false
}
