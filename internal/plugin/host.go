package plugin

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/config"
)

var reservedKeys = []string{"up", "k", "down", "j", "pgup", "pgdown", "home", "end", "f", "r", "q", "tab", "shift+tab", "left", "right", "h", "l", "ctrl+c"}

var filterMenuKeys = []string{"up", "k", "down", "j", " ", "f", "esc", "enter", "1", "2", "3", "4", "5", "6", "7", "8", "9"}

type usageError struct{ err error }

func (usage usageError) Error() string { return usage.err.Error() }
func (usage usageError) Unwrap() error { return usage.err }

func UsageError(err error) error {
	if err == nil {
		return nil
	}
	return usageError{err: err}
}

type pendingColumn struct {
	plugin string
	board  string
	column Column
}

type pendingAction struct {
	plugin string
	board  string
	action Action
}

type Host struct {
	path    string
	file    *config.File
	current string

	sections    []string
	boards      []Board
	boardOwners []string
	columns     []pendingColumn
	actions     []pendingAction
	events      *eventHub
	tools       []pendingTool
	feeds       []pendingFeed
	checks      []Check
	shutdowns   []func()
	available   []Plugin
	model       *Model
}

func NewHost(path string, file *config.File, available []Plugin) (*Host, error) {
	host := &Host{path: path, file: file, events: newEventHub(), available: available}
	if err := host.setUp(file, available); err != nil {
		var usage usageError
		if errors.As(err, &usage) {
			return nil, err
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	host.addOwnChecks()
	return host, nil
}

func (host *Host) setUp(file *config.File, available []Plugin) error {
	names := make([]string, len(available))
	for index, plugin := range available {
		names[index] = plugin.Name()
	}
	var enabled []string
	for _, name := range file.Plugins {
		index := slices.Index(names, name)
		if index < 0 {
			return fmt.Errorf("plugins contains unknown plugin %q; registered plugins: %s", name, strings.Join(names, ", "))
		}
		if slices.Contains(enabled, name) {
			return fmt.Errorf("plugins lists %q more than once", name)
		}
		enabled = append(enabled, name)
		host.current = name
		if err := available[index].Setup(host); err != nil {
			return err
		}
	}
	host.current = ""

	if err := file.RejectUnknownSections(append(slices.Clone(names), host.sections...)...); err != nil {
		return err
	}
	return host.resolveContributions()
}

func (host *Host) resolveContributions() error {
	for index, board := range host.boards {
		if board.Name == "" {
			return fmt.Errorf("plugin %q registers a board without a name", host.boardOwners[index])
		}
		if first, _ := host.boardIndex(board.Name); first != index {
			return fmt.Errorf("plugins %q and %q both register a board named %q", host.boardOwners[first], host.boardOwners[index], board.Name)
		}
	}
	for _, added := range host.columns {
		index, found := host.boardIndex(added.board)
		if !found {
			return fmt.Errorf("plugin %q adds a column to board %q, which no enabled plugin registers", added.plugin, added.board)
		}
		host.boards[index].Columns = append(host.boards[index].Columns, added.column)
	}
	for _, added := range host.actions {
		index, found := host.boardIndex(added.board)
		if !found {
			return fmt.Errorf("plugin %q adds an action to board %q, which no enabled plugin registers", added.plugin, added.board)
		}
		host.boards[index].Actions = append(host.boards[index].Actions, added.action)
	}
	for index, board := range host.boards {
		if err := validateBoard(board, host.boardOwners[index]); err != nil {
			return err
		}
	}
	if err := host.validateFeeds(); err != nil {
		return err
	}
	return host.validateTools()
}

func (host *Host) validateFeeds() error {
	var names []string
	for _, added := range host.feeds {
		switch {
		case added.feed.Name == "":
			return fmt.Errorf("plugin %q registers a feed without a name", added.plugin)
		case added.feed.Poll == nil:
			return fmt.Errorf("plugin %q registers feed %q without a Poll function", added.plugin, added.feed.Name)
		case added.feed.Interval < 0:
			return fmt.Errorf("plugin %q registers feed %q with a negative Interval", added.plugin, added.feed.Name)
		case slices.Contains(names, added.feed.Name):
			return fmt.Errorf("plugin %q registers a feed named %q, which another feed already has", added.plugin, added.feed.Name)
		}
		names = append(names, added.feed.Name)
	}
	return nil
}

func (host *Host) boardIndex(name string) (int, bool) {
	index := slices.IndexFunc(host.boards, func(board Board) bool { return board.Name == name })
	return index, index >= 0
}

func validateBoard(board Board, owner string) error {
	if board.Load == nil && board.Screen == nil {
		return fmt.Errorf("plugin %q registers board %q without a Load function", owner, board.Name)
	}
	if board.RefreshInterval < 0 {
		return fmt.Errorf("plugin %q registers board %q with a negative RefreshInterval", owner, board.Name)
	}
	flexible := 0
	for _, column := range board.Columns {
		if column.Cell == nil {
			return fmt.Errorf("board %q has column %q without a Cell function", board.Name, column.Header)
		}
		if column.Flexible {
			flexible++
		}
		if column.Within == "" {
			continue
		}
		hostColumn := slices.IndexFunc(board.Columns, func(other Column) bool { return other.Header == column.Within })
		if hostColumn < 0 {
			return fmt.Errorf("board %q has column %q within column %q, which the board does not have", board.Name, column.Header, column.Within)
		}
		if board.Columns[hostColumn].Within != "" {
			return fmt.Errorf("board %q has column %q within column %q, which is itself within column %q", board.Name, column.Header, column.Within, board.Columns[hostColumn].Within)
		}
	}
	if flexible > 1 {
		return fmt.Errorf("board %q has %d flexible columns; at most one may be flexible", board.Name, flexible)
	}
	var keys []string
	for _, action := range board.Actions {
		if action.Run == nil {
			return fmt.Errorf("board %q has an action on %q without a Run function", board.Name, cmp.Or(action.Key, action.Label))
		}
		if action.Takes != "" {
			if action.Label == "" {
				return fmt.Errorf("board %q has an action that takes %q values without a Label, which is what a screen offers", board.Name, action.Takes)
			}
			continue
		}
		if slices.Contains(reservedKeys, action.Key) {
			return fmt.Errorf("board %q has an action on %q, a key the board uses itself", board.Name, action.Key)
		}
		if slices.Contains(keys, action.Key) {
			return fmt.Errorf("board %q has two actions on the key %q", board.Name, action.Key)
		}
		keys = append(keys, action.Key)
	}
	for _, facet := range board.Facets {
		if facet.Value == nil {
			return fmt.Errorf("board %q has facet %q without a Value function", board.Name, facet.Title)
		}
		if facet.OptionsFromRows && facet.Single {
			return fmt.Errorf("board %q facet %q takes options from the rows, so it cannot also be a single facet", board.Name, facet.Title)
		}
		if facet.CycleKey != "" && slices.Contains(filterMenuKeys, facet.CycleKey) {
			return fmt.Errorf("board %q facet %q cycles on %q, a key the filter menu uses itself", board.Name, facet.Title, facet.CycleKey)
		}
	}
	return nil
}

func (host *Host) Section(name string, target any) error {
	if !slices.Contains(host.sections, name) {
		host.sections = append(host.sections, name)
	}
	return host.file.Section(name, target)
}

func (host *Host) Enabled(pluginName string) bool {
	return slices.Contains(host.file.Plugins, pluginName)
}

func (host *Host) OnShutdown(shutdown func()) {
	host.shutdowns = append(host.shutdowns, shutdown)
}

func (host *Host) ResolvePath(path string) (string, error) {
	return config.ResolveInDirectory(path, host.file.Directory)
}

func (host *Host) Editor() config.Editor { return host.file.Editor }

func (host *Host) Row(boardName, key string) (Row, bool) {
	if host.model == nil {
		return nil, false
	}
	index, found := host.model.boardIndexOf(boardName)
	if !found {
		return nil, false
	}
	return host.model.boards[index].rowWithKey(key)
}

func (host *Host) AddBoard(board Board) {
	host.boards = append(host.boards, board)
	host.boardOwners = append(host.boardOwners, host.current)
}

func (host *Host) AddColumn(boardName string, column Column) {
	host.columns = append(host.columns, pendingColumn{plugin: host.current, board: boardName, column: column})
}

func (host *Host) AddAction(boardName string, action Action) {
	host.actions = append(host.actions, pendingAction{plugin: host.current, board: boardName, action: action})
}
