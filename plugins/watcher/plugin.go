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
	"github.com/ghmeier/pr-tui/plugins/agentplans"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

const pluginName = "watcher"

func init() {
	plugin.Register(&watcherPlugin{})
}

type watcherPlugin struct{}

func (*watcherPlugin) Name() string { return pluginName }

func (*watcherPlugin) Description() string {
	return "an agent that acts on board events, such as comments and failing checks; needs [mcp] address and claude."
}

var adviceSources plugin.AdviceSources

// RegisterAdvice adds a function that looks at the machine and suggests turning this plugin on.
// Providers call it from init, because only a provider knows which tools make the plugin usable.
func RegisterAdvice(advice func() []plugin.Finding) {
	adviceSources.Register(advice)
}

// Advice is what the registered providers suggest while the plugin is off.
func (*watcherPlugin) Advice() []plugin.Finding { return adviceSources.Advice() }

// Flags has nothing to register, because this plugin takes no command-line flags.
func (*watcherPlugin) Flags(*flag.FlagSet) {}

func (*watcherPlugin) Setup(host *plugin.Host) error {
	loaded, err := loadSettings(host.Section, host.ResolvePath)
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
	host.AddChecksOf(provider)
	loop := newTurnLoop(provider, loaded.maxTurnsPerHour, loaded.ignoredEvents, host.Publish)
	host.OnShutdown(loop.shutdown)
	loop.inScope = func(event plugin.Event) bool { return inScope(host, loaded.tiers, event) }
	suggestions := &suggestionBook{}
	host.AddTool(suggestTool(suggestions, loaded.tiers, host.Publish, time.Now))
	board := &watcherBoard{loop: loop, suggestions: suggestions, readOnly: host.ToolIsReadOnly}
	host.AddBoard(board.chatSpec())
	host.AddBoard(board.suggestionsSpec())
	if host.Enabled(pullrequests.BoardName) {
		host.AddColumn(pullrequests.BoardName, suggestionColumn(suggestions))
		host.AddAction(pullrequests.BoardName, suggestionAction(suggestions))
		host.AddAction(pullrequests.BoardName, messageAction(loop, func(row plugin.Row) string {
			return row.(pullrequests.Row).PullRequest.MessagePrefill()
		}))
		host.AddAction(pullrequests.BoardName, commentAction(loop))
	}
	if host.Enabled(agentplans.BoardName) {
		host.AddAction(agentplans.BoardName, messageAction(loop, func(row plugin.Row) string {
			return row.(agentplans.Row).MessagePrefill()
		}))
	}
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		var commands []tea.Cmd
		if loop.receive(events) {
			commands = append(commands, wakeChat)
		}
		if changesBoard(suggestions, events) {
			commands = append(commands, host.RefreshBoard(BoardName))
		}
		return tea.Batch(commands...)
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
