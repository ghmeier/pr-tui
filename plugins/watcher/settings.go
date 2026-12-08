package watcher

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/config"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

const (
	defaultProviderName    = "claude"
	defaultModel           = "sonnet"
	defaultMaxTurnsPerHour = 30
)

// ignoredEvent matches events by board and kind. An empty field matches every value.
type ignoredEvent struct {
	board string
	kind  string
}

// matches says whether the event is on the ignored board and of the ignored kind.
func (ignored ignoredEvent) matches(event plugin.Event) bool {
	return (ignored.board == "" || ignored.board == event.Board) && (ignored.kind == "" || ignored.kind == event.Kind)
}

// defaultIgnoredEvents are a pull request appearing, leaving before it is known whether it was
// merged or closed, and being closed without merging.
var defaultIgnoredEvents = []ignoredEvent{
	{board: pullrequests.BoardName, kind: pullrequests.EventOpened},
	{board: pullrequests.BoardName, kind: pullrequests.EventLeft},
	{board: pullrequests.BoardName, kind: pullrequests.EventClosed},
}

// efforts are the values that [watcher] effort accepts besides leaving it out.
var efforts = []string{"low", "medium", "high", "xhigh", "max"}

// defaultTiers are the tiers of the viewer's own pull requests.
var defaultTiers = []string{"my_drafts", "my_awaiting_review", "my_reviewed"}

type settings struct {
	providerName    string
	model           string
	effort          string
	maxTurnsPerHour int
	// tiers are the pull request tiers the watcher acts on and wakes for.
	tiers []string
	// ignoredEvents are the events that never wake the watcher.
	ignoredEvents []ignoredEvent
	// instructionsFile is the absolute path of the file with more instructions, or empty.
	instructionsFile string
	instructions     string
}

// loadSettings reads the [watcher] table. The table is optional. A relative instructions_file is
// found from the directory of the configuration file.
func loadSettings(decodeSection func(name string, target any) error, configDirectory string) (settings, error) {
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
		path, err := instructionsPath(section.InstructionsFile, configDirectory)
		if err != nil {
			return settings{}, err
		}
		loaded.instructionsFile = path
	}
	return loaded, nil
}

// instructionsPath expands a leading ~, resolves a relative path against the directory of the
// configuration file, and checks that the file is there.
func instructionsPath(path, configDirectory string) (string, error) {
	expanded, err := config.ExpandHome(path)
	if err != nil {
		return "", fmt.Errorf("[%s] instructions_file: %w", pluginName, err)
	}
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(configDirectory, expanded)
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
