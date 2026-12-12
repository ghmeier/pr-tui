package watcher

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

const (
	defaultProviderName    = "claude"
	defaultModel           = "sonnet"
	defaultMaxTurnsPerHour = 30
)

type ignoredEvent struct {
	board string
	kind  string
}

func (ignored ignoredEvent) matches(event plugin.Event) bool {
	return (ignored.board == "" || ignored.board == event.Board) && (ignored.kind == "" || ignored.kind == event.Kind)
}

var defaultIgnoredEvents = []ignoredEvent{
	{board: pullrequests.BoardName, kind: pullrequests.EventOpened},
	{board: pullrequests.BoardName, kind: pullrequests.EventLeft},
	{board: pullrequests.BoardName, kind: pullrequests.EventClosed},
}

var efforts = []string{"low", "medium", "high", "xhigh", "max"}

var defaultTiers = pullrequests.DefaultAgentTierNames()

type settings struct {
	providerName     string
	model            string
	effort           string
	maxTurnsPerHour  int
	tiers            []string
	ignoredEvents    []ignoredEvent
	instructionsFile string
	instructions     string
}

func loadSettings(decodeSection func(name string, target any) error, resolvePath func(path string) (string, error)) (settings, error) {
	var section struct {
		Provider        string    `toml:"provider"`
		Model           *string   `toml:"model"`
		Effort          string    `toml:"effort"`
		MaxTurnsPerHour *int      `toml:"max_turns_per_hour"`
		Tiers           *[]string `toml:"tiers"`
		IgnoredEvents   *[]struct {
			Board string `toml:"board"`
			Kind  string `toml:"kind"`
		} `toml:"ignored_events"`
		InstructionsFile string `toml:"instructions_file"`
		Instructions     string `toml:"instructions"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return settings{}, err
	}
	loaded := settings{
		providerName:    cmp.Or(section.Provider, defaultProviderName),
		model:           defaultModel,
		effort:          section.Effort,
		maxTurnsPerHour: defaultMaxTurnsPerHour,
		tiers:           slices.Clone(defaultTiers),
		ignoredEvents:   slices.Clone(defaultIgnoredEvents),
		instructions:    section.Instructions,
	}
	if section.Model != nil {
		loaded.model = *section.Model
	}
	if loaded.model == "" {
		return settings{}, fmt.Errorf("[%s] model must name a model, such as %q", pluginName, defaultModel)
	}
	if loaded.effort != "" && !slices.Contains(efforts, loaded.effort) {
		return settings{}, fmt.Errorf("[%s] effort must be one of %s, not %q", pluginName, strings.Join(efforts, ", "), loaded.effort)
	}
	if section.MaxTurnsPerHour != nil {
		loaded.maxTurnsPerHour = *section.MaxTurnsPerHour
	}
	if loaded.maxTurnsPerHour < 1 {
		return settings{}, fmt.Errorf("[%s] max_turns_per_hour must be at least 1, not %d", pluginName, loaded.maxTurnsPerHour)
	}
	if section.Tiers != nil {
		loaded.tiers = *section.Tiers
	}
	if err := pullrequests.CheckTierNames(pluginName, "tiers", loaded.tiers); err != nil {
		return settings{}, err
	}
	if section.IgnoredEvents != nil {
		loaded.ignoredEvents = []ignoredEvent{}
		for index, entry := range *section.IgnoredEvents {
			if entry.Board == "" && entry.Kind == "" {
				return settings{}, fmt.Errorf("[%s] ignored_events entry %d needs a board, a kind, or both", pluginName, index+1)
			}
			loaded.ignoredEvents = append(loaded.ignoredEvents, ignoredEvent{board: entry.Board, kind: entry.Kind})
		}
	}
	if section.InstructionsFile != "" {
		path, err := instructionsPath(section.InstructionsFile, resolvePath)
		if err != nil {
			return settings{}, err
		}
		loaded.instructionsFile = path
	}
	return loaded, nil
}

func instructionsPath(path string, resolvePath func(path string) (string, error)) (string, error) {
	expanded, err := resolvePath(path)
	if err != nil {
		return "", fmt.Errorf("[%s] instructions_file: %w", pluginName, err)
	}
	info, err := os.Stat(expanded)
	if err != nil {
		return "", fmt.Errorf("[%s] instructions_file cannot be read: %w", pluginName, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("[%s] instructions_file %s is a directory, not a file", pluginName, expanded)
	}
	return expanded, nil
}
