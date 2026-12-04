// Package watcher wakes an agent when boards report events, to move the person's pull requests
// toward merging. The agent reads and acts only through the tools that prs serves, and those leave
// out marking a pull request ready and merging it. It has no agent-specific code: the agent is a
// Provider.
package watcher

import (
	"flag"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

const pluginName = "watcher"

func init() {
	plugin.Register(&watcherPlugin{})
}

type watcherPlugin struct{}

func (*watcherPlugin) Name() string { return pluginName }

// Flags has nothing to register, because this plugin takes no command-line flags.
func (*watcherPlugin) Flags(*flag.FlagSet) {}

func (*watcherPlugin) Setup(host *plugin.Host) error {
	loaded, err := loadSettings(host.Section)
	if err != nil {
		return err
	}
	if host.ToolServerURL() == "" {
		return fmt.Errorf("[%s] needs [mcp] address, because the watcher reads the board through prs's tools", pluginName)
	}
	provider, err := newProvider(loaded.providerName, ProviderSettings{
		Model: loaded.model, Instructions: instructionsWith(loaded.instructions), ToolServerURL: host.ToolServerURL(),
	})
	if err != nil {
		return err
	}
	loop := newTurnLoop(provider, loaded.maxTurnsPerHour, host.Publish)
	suggestions := &suggestionBook{}
	host.AddTool(suggestTool(suggestions, host.Publish, time.Now))
	host.AddBoard((&watcherBoard{loop: loop, suggestions: suggestions}).spec())
	if host.Enabled(pullrequests.BoardName) {
		host.AddColumn(pullrequests.BoardName, suggestionColumn(suggestions))
	}
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		loop.receive(events)
		if changesBoard(suggestions, events) {
			return host.RefreshBoard(BoardName)
		}
		return nil
	})
	return nil
}
