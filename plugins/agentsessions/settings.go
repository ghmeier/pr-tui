package agentsessions

import (
	"cmp"
	"fmt"
)

const (
	defaultProviderName = "claude"
	defaultRelayModel   = "haiku"
)

type settings struct {
	providerName string
	relayModel   string
	// windowCommand opens a terminal window for start_session, or is empty when start_session is off.
	windowCommand []string
}

// loadSettings reads the [agent_sessions] table. The table is optional.
func loadSettings(decodeSection func(name string, target any) error) (settings, error) {
	var section struct {
		Provider   string  `toml:"provider"`
		RelayModel *string `toml:"relay_model"`
		// WindowCommand is a pointer so that an empty list can be told from a missing key.
		WindowCommand *[]string `toml:"window_command"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return settings{}, err
	}
	loaded := settings{providerName: cmp.Or(section.Provider, defaultProviderName), relayModel: defaultRelayModel}
	if section.RelayModel != nil {
		loaded.relayModel = *section.RelayModel
	}
	if loaded.relayModel == "" {
		return settings{}, fmt.Errorf("[%s] relay_model must name a model, such as %q", pluginName, defaultRelayModel)
	}
	if section.WindowCommand != nil {
		windowCommand := *section.WindowCommand
		if len(windowCommand) == 0 || windowCommand[0] == "" {
			return settings{}, fmt.Errorf("[%s] window_command must start with the program that opens the window, such as \"kitty\"; leave it out to turn start_session off", pluginName)
		}
		loaded.windowCommand = windowCommand
	}
	return loaded, nil
}
