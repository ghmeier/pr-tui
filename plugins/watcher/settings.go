package watcher

import (
	"cmp"
	"fmt"
)

const (
	defaultProviderName    = "claude"
	defaultModel           = "sonnet"
	defaultMaxTurnsPerHour = 30
)

type settings struct {
	providerName    string
	model           string
	maxTurnsPerHour int
	instructions    string
}

// loadSettings reads the [watcher] table. The table is optional.
func loadSettings(decodeSection func(name string, target any) error) (settings, error) {
	var section struct {
		Provider        string  `toml:"provider"`
		Model           *string `toml:"model"`
		MaxTurnsPerHour *int    `toml:"max_turns_per_hour"`
		Instructions    string  `toml:"instructions"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return settings{}, err
	}
	loaded := settings{
		providerName:    cmp.Or(section.Provider, defaultProviderName),
		model:           defaultModel,
		maxTurnsPerHour: defaultMaxTurnsPerHour,
		instructions:    section.Instructions,
	}
	if section.Model != nil {
		loaded.model = *section.Model
	}
	if loaded.model == "" {
		return settings{}, fmt.Errorf("[%s] model must name a model, such as %q", pluginName, defaultModel)
	}
	if section.MaxTurnsPerHour != nil {
		loaded.maxTurnsPerHour = *section.MaxTurnsPerHour
	}
	if loaded.maxTurnsPerHour < 1 {
		return settings{}, fmt.Errorf("[%s] max_turns_per_hour must be at least 1, not %d", pluginName, loaded.maxTurnsPerHour)
	}
	return loaded, nil
}
