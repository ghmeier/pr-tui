// Package watcher wakes an agent when boards report events, to move the person's pull requests
// toward merging. The agent reads and acts only through the tools that prs serves, and those leave
// out marking a pull request ready and merging it. It has no agent-specific code: the agent is a
// Provider.
package watcher

import (
	"flag"
	"fmt"
	"slices"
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
	loaded, err := loadSettings(host.Section, host.ConfigDirectory())
	if err != nil {
		return err
	}
	if host.ToolServerURL() == "" {
		return fmt.Errorf("[%s] needs [mcp] address, because the watcher reads the board through prs's tools", pluginName)
	}
	provider, err := newProvider(loaded.providerName, ProviderSettings{
		Model: loaded.model, Effort: loaded.effort, ToolServerURL: host.ToolServerURL(),
		Instructions: func() (string, error) { return instructionsFor(loaded) },
	})
	if err != nil {
		return err
	}
	loop := newTurnLoop(provider, loaded.maxTurnsPerHour, host.Publish)
	loop.ignoredEvents = loaded.ignoredEvents
	loop.inScope = func(event plugin.Event) bool { return inScope(host, loaded.tiers, event) }
	suggestions := &suggestionBook{}
	host.AddTool(suggestTool(suggestions, loaded.tiers, host.Publish, time.Now))
	board := &watcherBoard{loop: loop, suggestions: suggestions, readOnly: host.ToolIsReadOnly}
	host.AddBoard(board.chatSpec())
	host.AddBoard(board.suggestionsSpec())
	if host.Enabled(pullrequests.BoardName) {
		host.AddColumn(pullrequests.BoardName, suggestionColumn(suggestions))
		host.AddAction(pullrequests.BoardName, suggestionAction(suggestions))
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

// inScope says whether an event may wake the watcher. A pull request event does only when its
// pull request is in one of the tiers, as the row of the event has it or, for an event without one, as
// the board has it; an event without a row whose pull request is gone from the board does not. Other
// events, such as a session's reply, always do. It reads the board, so it runs on the update loop.
func inScope(host *plugin.Host, tiers []string, event plugin.Event) bool {
	if event.Board != pullrequests.BoardName {
		return true
	}
	if row, hasRow := event.Row.(pullrequests.Row); hasRow {
		return inTiers(row, tiers)
	}
	row, found := host.Row(pullrequests.BoardName, event.RowKey)
	if !found {
		return false
	}
	return inTiers(row.(pullrequests.Row), tiers)
}

func inTiers(row pullrequests.Row, tiers []string) bool {
	return slices.ContainsFunc(tiers, row.InTier)
}
