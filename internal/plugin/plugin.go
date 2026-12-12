package plugin

import (
	"flag"
	"fmt"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/ui"
)

type Plugin interface {
	Name() string
	Flags(flags *flag.FlagSet)
	Setup(host *Host) error
}

var registered []Plugin

func Register(plugin Plugin) {
	for _, existing := range registered {
		if existing.Name() == plugin.Name() {
			panic(fmt.Sprintf("plugin %q is registered twice", plugin.Name()))
		}
	}
	registered = append(registered, plugin)
}

func Registered() []Plugin {
	return slices.Clone(registered)
}

func RegisterFlags(plugins []Plugin, flags *flag.FlagSet) {
	for _, plugin := range plugins {
		plugin.Flags(flags)
	}
}

type Row interface {
	Key() string
}

type Column struct {
	Header   string
	Flexible bool
	Wrap     bool
	MaxWidth int
	Cell     func(row Row, data any) []ui.Segment
	Load     func(rows []Row) []Fetch
	Restore  func(saved []byte) (map[string]any, error)
	Within   string
	Group    func(row Row, data any) string
	Changes  func(row Row, previous, current any) []Event
}

func TextColumn(header string, maxWidth int, flexible bool, text func(row Row) string) Column {
	return Column{Header: header, MaxWidth: maxWidth, Flexible: flexible, Cell: func(row Row, _ any) []ui.Segment {
		return ui.PlainSegments(text(row))
	}}
}

type Fetch func() (map[string]any, error)

type Selection struct {
	Row   Row
	Data  func(columnHeader string) any
	Value any

	boardIndex int
	cell       func(columnHeader string) []ui.Segment
	latest     func() (Selection, bool)
	actions    []Action
}

func (selection Selection) Cell(columnHeader string) []ui.Segment {
	if selection.cell == nil {
		return nil
	}
	return selection.cell(columnHeader)
}

func (selection Selection) Run(effect Effect) tea.Cmd {
	return func() tea.Msg {
		return effectMessage{board: selection.boardIndex, effect: effect}
	}
}

func (selection Selection) RunAction(key string) tea.Cmd {
	return func() tea.Msg {
		return actionMessage{board: selection.boardIndex, rowKey: selection.Row.Key(), fallback: selection.Row, key: key}
	}
}

func (selection Selection) Latest() Selection {
	if selection.latest != nil {
		if latest, found := selection.latest(); found {
			return latest
		}
	}
	return selection
}

func (selection Selection) current() (Selection, bool) {
	if selection.latest == nil {
		return selection, true
	}
	return selection.latest()
}

func (selection Selection) Offers(kind string) []ChoiceOption {
	selection, found := selection.current()
	if !found {
		return nil
	}
	var offers []ChoiceOption
	for _, action := range selection.actions {
		if action.Takes == kind && action.offeredFor(selection) {
			offers = append(offers, ChoiceOption{Key: action.Key, Label: action.Label})
		}
	}
	return offers
}

func (selection Selection) ActionLabel(key string) (label string, applies bool) {
	selection, found := selection.current()
	if !found {
		return "", false
	}
	for _, action := range selection.actions {
		if action.Takes != "" || action.Key != key {
			continue
		}
		if label, applies := action.LabelOf(selection); applies {
			return label, true
		}
	}
	return "", false
}

func (selection Selection) RunOffer(label string, value any) tea.Cmd {
	return func() tea.Msg {
		return offerMessage{board: selection.boardIndex, rowKey: selection.Row.Key(), label: label, value: value}
	}
}

func (action Action) offeredFor(selection Selection) bool {
	return action.Applies == nil || action.Applies(selection)
}

type Action struct {
	Key        string
	Takes      string
	Applies    func(selection Selection) bool
	WithoutRow bool
	Label      string
	LabelFor   func(row Row) string
	Run        func(selection Selection) Effect
}

func (action Action) LabelOf(selection Selection) (label string, applies bool) {
	if selection.Row == nil {
		return action.Label, action.LabelFor == nil && action.Applies == nil
	}
	if !action.offeredFor(selection) {
		return "", false
	}
	if action.LabelFor == nil {
		return action.Label, true
	}
	label = action.LabelFor(selection.Row)
	return label, label != ""
}

type ChoiceOption struct {
	Key   string
	Label string
}

func UnkeyedOptions(labels []string) []ChoiceOption {
	options := make([]ChoiceOption, len(labels))
	for index, label := range labels {
		options[index].Label = label
	}
	return options
}

type Choice struct {
	Question string
	Options  []ChoiceOption
	Current  string
	Cancel   func() Effect
	Menu     bool
	Pick     func(option string) Effect
}

type Effect struct {
	Notice     string
	Then       tea.Cmd
	Choice     *Choice
	Confirm    string
	Command    func() error
	Refresh    bool
	RefreshRow Row
	After      tea.Cmd
	Copy       string
	Screen     Screen
	Edit       *Edit
}

type Edit struct {
	Text string
	Done func(text string) tea.Cmd
}

type Typing interface {
	Typing() bool
}

type Screen interface {
	Init() tea.Cmd
	Update(message tea.Msg) (Screen, tea.Cmd)
	View(width, height int) string
	Help() []string
	Status() string
}

type CommandFinished struct {
	Err     error
	Offered any
}

type FacetOption struct {
	Value string
	Label string
}

type Facet struct {
	Title           string
	Options         []FacetOption
	OptionsFromRows bool
	Value           func(row Row) string
	Single          bool
	Selected        []string
	CycleKey        string
}

func (board Board) displayTitle() string {
	if board.Tab == "" {
		return board.Title
	}
	return board.Tab + " · " + board.Title
}

type Board struct {
	Name            string
	Title           string
	Tab             string
	Weight          int
	Screen          func(selection Selection) Screen
	RefreshInterval time.Duration
	Busy            func(rows []Row) bool
	RowNoun         string
	Load            func() ([]Row, error)
	Restore         func(saved []byte) ([]Row, error)
	Reload          func(row Row) (Row, error)
	Tail            bool
	Section         func(row Row) int
	Changes         func(previous, current Row) []Event
	Columns         []Column
	Actions         []Action
	Facets          []Facet
}

type Feed struct {
	Name     string
	Poll     func() ([]Event, error)
	Interval time.Duration
}
