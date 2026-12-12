// Package plugin is the host that boards are built on. A plugin registers contributions, such
// as a board or a column on another plugin's board, and the host owns everything generic
// about showing them: the table, cursor, filter menu, refresh, status line, confirmation and
// tabs.
package plugin

import (
	"flag"
	"fmt"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/ui"
)

// Plugin is compiled in and registers itself from init.
type Plugin interface {
	// Name is also the name of the plugin's configuration table.
	Name() string
	// Flags registers the plugin's command-line flags. It is called for every registered
	// plugin, enabled or not, because flags are parsed before the configuration is read.
	Flags(flags *flag.FlagSet)
	// Setup reads the plugin's configuration and registers its contributions.
	Setup(host *Host) error
}

var registered []Plugin

// Register makes a plugin available to be enabled in the configuration file. Plugins call it
// from init, so a program gets the plugins it imports.
func Register(plugin Plugin) {
	for _, existing := range registered {
		if existing.Name() == plugin.Name() {
			panic(fmt.Sprintf("plugin %q is registered twice", plugin.Name()))
		}
	}
	registered = append(registered, plugin)
}

// Registered returns the plugins passed to Register, in registration order.
func Registered() []Plugin {
	return slices.Clone(registered)
}

// RegisterFlags lets every plugin declare its command-line flags.
func RegisterFlags(plugins []Plugin, flags *flag.FlagSet) {
	for _, plugin := range plugins {
		plugin.Flags(flags)
	}
}

// Row is one line of a board.
type Row interface {
	// Key is the row's identity across refreshes, such as a URL. The cursor and the loaded
	// column data follow it.
	Key() string
}

// Column is one column of a board's table.
type Column struct {
	Header string
	// Flexible marks the column that shrinks when the table is wider than the terminal. At
	// most one column of a board is flexible.
	Flexible bool
	// Wrap makes the column's text continue on as many lines as it needs instead of being cut. A
	// row is as tall as its tallest wrapped cell, and its other cells sit on the first line. A
	// wrapping column also shrinks to fit the width, as a flexible one does.
	Wrap bool
	// MaxWidth is the widest the column is drawn; zero means no limit.
	MaxWidth int
	// Cell draws the column for a row. The data is nil until a fetch from Load has delivered
	// a value for the row. It runs on the update loop, so it must return quickly.
	Cell func(row Row, data any) []ui.Segment
	// Load is optional. It returns independent fetches that run in the background after each
	// refresh, each delivering values keyed by Row.Key. Delivered values survive later
	// refreshes. Load itself runs on the update loop and must return quickly without
	// blocking; the work belongs in the fetches it returns.
	Load func(rows []Row) []Fetch
	// Restore is optional, and is used only on a board that has a Restore of its own. A column
	// that sets it has its values saved and restored with the board's rows: the interactive program
	// writes the values the fetches delivered, as JSON keyed by row, and the next run shows them
	// until a fetch delivers a newer one. Restore decodes the saved bytes; set it to
	// RestoreValues with the type of the values, which must encode and decode through
	// encoding/json. Values that fail to decode are ignored. A restored value is not what Changes
	// compares the first fetched value with, so that fetch sets the baseline as it would after
	// a start without one.
	Restore func(saved []byte) (map[string]any, error)
	// Within, when set, is the header of another column on the same board. This column is then
	// not drawn as a column of its own: its cell is drawn at the end of that column's cell, after
	// a space, and it loads and delivers data like any other column, so Selection.Data still
	// finds it by its own Header.
	Within string
	// Group, when set, clusters the rows of a section that share a non-empty value: each moves up
	// to just after the first row with that value, keeping their order. It runs on the update loop
	// whenever the column's data arrives, so rows may move once after a refresh.
	Group func(row Row, data any) string
	// Changes, when set, compares the value a fetch delivers for a row with the one delivered
	// before for that row. It is not called for the first value a row gets, which sets the
	// baseline. It runs on the update loop.
	Changes func(row Row, previous, current any) []Event
}

// TextColumn is a column that draws plain text from each row, such as one that only reads a
// field. A maxWidth of zero means no limit.
func TextColumn(header string, maxWidth int, flexible bool, text func(row Row) string) Column {
	return Column{Header: header, MaxWidth: maxWidth, Flexible: flexible, Cell: func(row Row, _ any) []ui.Segment {
		return ui.PlainSegments(text(row))
	}}
}

// Fetch is one background lookup of column data. A fetch that fails leaves its cells unloaded.
// Fetches run on background goroutines, several at once.
type Fetch func() (map[string]any, error)

// Selection is the row an action was invoked on, and the way for a screen or a background
// command to hand an effect back to the board that row belongs to.
type Selection struct {
	Row Row
	// Data is the loaded value of the column with the given header for this row, or nil. It
	// reads a copy made when the selection was built, so it is safe to call from any
	// goroutine, including an Effect.Command.
	Data func(columnHeader string) any
	// Value is what a screen offered the action for, or nil when the action ran from its key.
	Value any

	boardIndex int
	// cell draws the row's cell of the column with the given header from the data this selection
	// copied.
	cell func(columnHeader string) []ui.Segment
	// latest is the selection for the same row built from the board's rows and data as they are
	// now, which differ from this selection's copy once more has loaded. It is false when the
	// board no longer has the row.
	latest func() (Selection, bool)
	// actions are all of the board's actions. They never change after setup, so a selection
	// shares them safely with any goroutine.
	actions []Action
}

// Cell is the row's cell of the column with the given header, drawn from this selection's copy
// of the loaded data and followed by the cells of the columns drawn within it, exactly as the
// table draws them. It is nil for a header the board does not have. It calls Column.Cell, so it runs
// on the update loop.
func (selection Selection) Cell(columnHeader string) []ui.Segment {
	if selection.cell == nil {
		return nil
	}
	return selection.cell(columnHeader)
}

// Run has the host carry out an effect for this selection's board, from a screen or a
// background command. The effect applies to the board the selection came from, whichever
// board is in view when it arrives.
func (selection Selection) Run(effect Effect) tea.Cmd {
	return func() tea.Msg {
		return effectMessage{board: selection.boardIndex, effect: effect}
	}
}

// RunAction has the host run the board's action with the given key on the row as the board has
// it now, found by this selection's row key among all the rows the board has loaded and not
// only the visible ones. When that row is gone it runs on this selection's own row. It is
// exactly as if the key had been pressed on the board, including the question the action asks.
// A key the board has no action for, or whose action does not apply to the row, does nothing.
func (selection Selection) RunAction(key string) tea.Cmd {
	return func() tea.Msg {
		return actionMessage{board: selection.boardIndex, rowKey: selection.Row.Key(), fallback: selection.Row, key: key}
	}
}

// Latest is this selection rebuilt from the board's rows and data as they are now, found by the
// row's key among all the rows the board has loaded, or this selection when the board no longer
// has the row. Row and Data, in contrast, stay as they were when the selection was built. A screen
// uses it to decide what to show from what has loaded since it opened. It reads the board, so
// call it only on the update loop, such as from a screen's Update or View.
func (selection Selection) Latest() Selection {
	if selection.latest != nil {
		if latest, found := selection.latest(); found {
			return latest
		}
	}
	return selection
}

// current is this selection rebuilt from the board as it is now, or false when the board no longer
// has the row. A selection that was not built from a board is its own current.
func (selection Selection) current() (Selection, bool) {
	if selection.latest == nil {
		return selection, true
	}
	return selection.latest()
}

// Offers lists the board's actions that take the kind of value and apply to the row as the board
// has it now, in the order they were added, as the options of a choice: each has the action's key
// and label. A screen with a value of that kind shows them as a Choice. The row's data may have
// loaded since the screen opened, so Applies sees the board's current data rather than this
// selection's copy, as RunOffer does. It runs the actions' Applies functions, so call it only on
// the update loop.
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

// ActionLabel is the label of the board's action with the key, and whether that action applies
// to the row as the board has it now, so that a screen can show the key in its help only while
// pressing it does something. As when a key is pressed on the board, the first action with the
// key that applies wins, and an action that takes a value is not considered. It runs the actions'
// Applies functions, so call it only on the update loop.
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

// RunOffer has the host run the board's action with that label for the value, on the row as the
// board has it now. The action reads the value from Selection.Value, and its effect is applied
// like any other. When the board no longer has the row, or has no such action or the action no
// longer applies, the board shows a notice saying so and nothing runs.
func (selection Selection) RunOffer(label string, value any) tea.Cmd {
	return func() tea.Msg {
		return offerMessage{board: selection.boardIndex, rowKey: selection.Row.Key(), label: label, value: value}
	}
}

// offeredFor is whether a screen may offer the action for the selection.
func (action Action) offeredFor(selection Selection) bool {
	return action.Applies == nil || action.Applies(selection)
}

// Action is something that can be done to the selected row, either with a key on the board or,
// when it takes a kind of value, as an offer from a screen.
type Action struct {
	// Key is the key that runs the action on the board. For an action that takes a value it is
	// instead the key that picks the action in a choice that offers it, and the board never binds
	// it.
	Key string
	// Takes, when set, is the kind of value the action works on, such as "comment". A screen
	// offers such an action, by its label, for a value of that kind, and its Run reads the value
	// from Selection.Value. The board does not bind its key and the help line does not show it.
	Takes string
	// Applies, when set, says whether the action applies to the selection: a screen offers an
	// action that takes a value only if it does, and a keyed action that does not apply is hidden
	// from the help line and its key does nothing, as when LabelFor returns "". It runs on the
	// update loop, so it must return quickly.
	Applies func(selection Selection) bool
	// WithoutRow lets the key run on a board that has no rows, as when the action starts
	// something that is not about a row. Run then gets a Selection whose Row is nil. Other
	// actions do nothing on an empty board, because they need a row to act on.
	WithoutRow bool
	// Label is shown in the help line. An empty label hides the action there. An action that
	// takes a value needs one, because it is what a screen offers.
	Label string
	// LabelFor, when set, replaces Label for the selected row. An empty label means the action
	// does not apply to that row: it is hidden from the help line and its key does nothing. It
	// runs on the update loop, so it must return quickly.
	LabelFor func(row Row) string
	// Run describes what the key does. It runs on the update loop, so it must return quickly
	// without blocking; slow work belongs in the returned Effect's Command.
	Run func(selection Selection) Effect
}

// LabelOf is the action's label for the selection's row, and whether the action applies to it.
// A selection without a row, which an empty board has, applies only to an action with neither
// LabelFor nor Applies.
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

// ChoiceOption is one option of a choice.
type ChoiceOption struct {
	// Key picks the option. Without one, the option gets the next free number from 1. A key that
	// an earlier option already holds, and esc, count as no key.
	Key   string
	Label string
}

// UnkeyedOptions makes an option of each label with no key, so that a choice numbers them.
func UnkeyedOptions(labels []string) []ChoiceOption {
	options := make([]ChoiceOption, len(labels))
	for index, label := range labels {
		options[index].Label = label
	}
	return options
}

// Choice asks for one of a few options in the status line. Each option is picked with its key,
// so an option keeps its key whichever other options are offered, and esc cancels. Options
// without a key take the numbers 1 to 9 in order, skipping numbers that another option holds;
// those past the ninth number are not shown. Menu ignores the keys.
type Choice struct {
	Question string
	Options  []ChoiceOption
	// Current is the label of the option to mark, or empty.
	Current string
	// Cancel, when set, returns what esc does. Without it esc does nothing.
	Cancel func() Effect
	// Menu shows the options in a list above the board, or at the bottom of a screen, instead of
	// in the status line. It suits a choice that can have more options than number keys: the list
	// scrolls, typing narrows it to the options that contain the typed text, ignoring case, the
	// arrows move the cursor, enter picks the option under it, backspace removes a typed
	// character, and esc cancels. Every key but ctrl+c goes to the menu, q included.
	Menu bool
	// Pick returns what choosing the option with that label does. It runs on the update loop, so
	// it must return quickly; slow work belongs in the returned Effect's Command.
	Pick func(option string) Effect
}

// Effect describes what an action does, so that the host can show notices, ask, and refresh.
type Effect struct {
	// Notice is shown in the status line while Command runs.
	Notice string
	// Then, when set, is a command the host starts along with the effect, so it runs while Command
	// does. The message it returns reaches the open screens like any message the host does not
	// recognise, so a screen can ask a question and get the work of the answer done by its own
	// command. It is dropped when Choice or Edit is set, and with Confirm it starts only after the
	// answer is yes. After is the one that waits for Command.
	Then tea.Cmd
	// Choice, when set, is asked before anything else, and the host does nothing else with this
	// effect. The effect that Pick returns for the chosen option is applied like any other, so
	// it may ask a question of its own.
	Choice *Choice
	// Confirm, when set, is a question the host asks before doing anything else: y or enter
	// accepts it, n or esc declines it.
	Confirm string
	// Command runs on a background goroutine. A failure shows "Failed: " and its first line.
	// State that it shares with a function that runs on the update loop needs a lock.
	Command func() error
	// Refresh reloads the whole board after Command succeeds, or at once when there is no
	// Command. It is an alternative to RefreshRow, which is cheaper when the command changed one
	// row.
	Refresh bool
	// RefreshRow reloads only this row, with the board's Reload, after Command succeeds, or at
	// once when there is no Command. A board without a Reload is reloaded whole, as Refresh does.
	// It is an alternative to Refresh.
	RefreshRow Row
	// After, when set, is a command the host starts once Command has succeeded, or along with the
	// effect when there is no Command. A failed Command never starts it, whereas Then starts while
	// Command is still running. It is dropped when Choice or Edit is set, and with Confirm it
	// starts only after the answer is yes. It suits work that depends on what Command did, such as
	// returning Host.PollFeed to pick up the event the action caused.
	After tea.Cmd
	// Copy, when set, is put on the clipboard on a background goroutine. The status line then
	// shows "Copied " and the text when it is one line, or "Copied N lines" when it has several,
	// unless the effect has a Notice of its own. A failure shows "Failed: " and its first line.
	Copy string
	// Screen, when set, opens a full-screen view.
	Screen Screen
	// Edit, when set, opens the user's editor, and the host does nothing else with this effect:
	// Command, After, Copy, Refresh, RefreshRow and Screen are ignored. Choice and Confirm are
	// still asked first, and Notice stays on the status line while the editor is open.
	Edit *Edit
}

// Edit asks for text in the user's editor: $VISUAL, else $EDITOR, else vi.
type Edit struct {
	// Text is what the editor opens with.
	Text string
	// Done receives the saved text with surrounding white space trimmed. It runs on the update
	// loop and returns what to do next, such as selection.Run(effect) or a screen's own
	// command. It is not called when the editor fails; the board shows "Editor failed: " and the
	// first line of the error instead.
	Done func(text string) tea.Cmd
}

// Typing is implemented by a screen that can take text in a pane. While Typing reports true the
// screen gets the keys that otherwise move the focus between panes or quit, because it may type
// with them.
type Typing interface {
	Typing() bool
}

// Screen is a full-screen view above the board, or the drawing of a pane when a board sets
// Board.Screen. While any screen is open it receives every key except ctrl+c, a CommandFinished
// whenever a command started by an effect finishes, and every message the host does not
// recognise, because screens run their own background commands. A screen must ignore messages
// that are not its own. A screen shows a notice by running an effect through its selection, so
// that the notice is the board's and appears where every notice does.
type Screen interface {
	Init() tea.Cmd
	// Update returns a nil Screen to close itself, or, in a pane, to give the focus to the next pane.
	Update(message tea.Msg) (Screen, tea.Cmd)
	// View draws the header and body in at most height lines. The host truncates each line to
	// the width, pads to the height, and draws the status and help lines below. A pane gets the
	// size of the pane.
	View(width, height int) string
	// Help is the screen's keys and labels, in pairs, for the help line. The host adds "esc back"
	// under a full screen, and the keys that move between panes and quit under a pane that is not
	// typing.
	Help() []string
	// Status says where the screen is, such as "file 2 of 5", shown dim on the status line when
	// there is no notice, question, or choice.
	Status() string
}

// CommandFinished is delivered to every open screen when a command that an effect started has
// finished, after the host has shown its outcome. A screen can use it to show what the command
// changed, because nothing else tells it. Err is the command's failure, or nil. Offered is the
// value that was given to Selection.RunOffer when the command came from the effect of that
// offered action, including an effect reached through a choice or confirmation the action
// asked, and nil for every other command. It lets a screen that handed a value over tell whose
// command finished when several are running.
type CommandFinished struct {
	Err     error
	Offered any
}

// FacetOption is one choice of a facet.
type FacetOption struct {
	Value string
	Label string
}

// Facet is a way of narrowing the rows of a board, shown in the filter menu.
type Facet struct {
	Title   string
	Options []FacetOption
	// OptionsFromRows adds an option for every other value that the loaded rows have, after
	// the fixed Options, sorted and labelled by value. The options are rebuilt after each load,
	// and one the rows no longer have disappears from the menu but keeps its selection in case
	// it returns. A new option is selected unless Selected names the initial selection. It
	// calls Value for every row on the update loop, so Value must return quickly. It cannot be
	// combined with Single.
	OptionsFromRows bool
	// Value is the option value a row has for this facet. It runs on the update loop, so it
	// must return quickly.
	Value func(row Row) string
	// Single means exactly one option is selected at a time.
	Single bool
	// Selected is the initial selection. Empty means every option, or the first one for a
	// single facet.
	Selected []string
	// CycleKey is an optional key that, while the filter menu is open, selects the next
	// option of a single facet.
	CycleKey string
}

// displayTitle is the title that tells a board apart from every other, which is the title of
// its tab followed by its own when it shares a tab.
func (board Board) displayTitle() string {
	if board.Tab == "" {
		return board.Title
	}
	return board.Tab + " · " + board.Title
}

// Board is a table of rows with its own columns, actions and facets.
type Board struct {
	// Name is what other plugins pass to AddColumn and AddAction.
	Name string
	// Title labels the board: it is the title of the board's tab, or of its pane when the board
	// shares a tab.
	Title string
	// Tab, when set, groups this board with the other boards of the same Tab into one tab with
	// that title, drawn side by side in registration order. The tab sits where its first board
	// was registered. Boards without a Tab get a tab of their own, titled by Title.
	Tab string
	// Weight is the board's share of the width of its row of panes, relative to the other boards
	// of that row. Zero counts as one, so boards that set no weight share the width equally.
	Weight int
	// Screen, when set, draws the board's pane with a screen instead of a table, and the board
	// needs no Load, Columns, or Facets: it is never loaded and has no rows, cursor, filter, or
	// refresh. The host makes the screen once, the first time the board's tab is shown, with a
	// selection that has no row, so selection.Run works as it does for any screen. While the pane
	// has the focus every key but tab, shift+tab, and ctrl+c goes to the screen's Update, except
	// that left, right, h, l, and q move the focus between panes and quit, as on a table, unless
	// the screen implements Typing and reports true. An Update that returns nil hands the focus to
	// the next pane of the tab instead of closing anything. A mouse event inside the pane reaches
	// the screen with X and Y counted from the top left corner of the area the screen draws in. The
	// screen also gets the messages the host does not handle, whether or not its tab is shown.
	Screen func(selection Selection) Screen
	// RefreshInterval, when set, is how often this board reloads instead of the configured
	// refresh_interval, unless Busy says there is nothing in progress. A board whose tab is not
	// shown never reloads faster than the configured refresh_interval.
	RefreshInterval time.Duration
	// Busy is optional. When it is set and reports false for the loaded rows, the board
	// refreshes at the configured refresh_interval instead of its RefreshInterval, so a board
	// that only needs to be quick while something is in progress does not stay quick. It runs on
	// the update loop and must return quickly.
	Busy func(rows []Row) bool
	// RowNoun says what the rows are, such as "open pull requests", for the status line.
	RowNoun string
	// Load fetches the rows. It runs on a background goroutine. State that it shares with a
	// function that runs on the update loop, such as Cell or Action.Run, needs a lock. When a
	// load fails it may still return the rows it has: the board shows them as it does after a
	// load that worked, and says that the refresh failed. A load that returns an error and no
	// rows leaves the rows already shown in place.
	Load func() ([]Row, error)
	// Restore is optional. A board that sets it has its rows saved and restored: the interactive
	// program writes the rows of each load that succeeded to the state directory, as JSON, and
	// the next run shows them as soon as it starts, until the first load replaces them. Restore
	// decodes the saved bytes; set it to RestoreRows with the board's row type, which must encode
	// and decode through encoding/json, so its fields that matter are exported. Rows that fail
	// to decode, as rows saved by an older version may, are ignored and the board starts empty.
	// Actions run on restored rows like on any other. Restored rows are not what Changes
	// compares the first load with, so the first load still reports nothing.
	Restore func(saved []byte) ([]Row, error)
	// Reload is optional. It returns the current version of one row, or nil when the row no
	// longer belongs on the board. It runs on a background goroutine, and it is what an
	// Effect.RefreshRow uses instead of Load.
	Reload func(row Row) (Row, error)
	// Tail, when set, makes the board read like a log: Load returns the rows oldest first, and the
	// cursor starts on the last row. After each load and each change of the filters the cursor
	// moves to the new last row if it was on the last row, so the newest rows stay in view. A
	// cursor moved up stays on its row until it returns to the last row, for example with end.
	Tail bool
	// Section, when set, ranks each row; lower sections are shown first, and rows keep the order
	// Load gave them within a section. It runs on the update loop.
	Section func(row Row) int
	// Changes is optional. After each load it compares a row before and after, and reports what
	// changed. previous is nil for a new row and current is nil for a row that left the board. It
	// also runs for a single row that was reloaded. It runs on the update loop and must return
	// quickly. A board's first load only sets the baseline, so it reports nothing.
	Changes func(previous, current Row) []Event
	Columns []Column
	Actions []Action
	Facets  []Facet
}

// Feed is a source of events that has to be polled, such as the list of what happened on a
// pull request. A source that only has to be compared before and after a load uses
// Board.Changes instead, and a plugin that knows an event as it happens uses Host.Publish.
// Register one with Host.AddFeed. The host delivers each event to the subscribers once, by its
// Event.ID, and remembers the most recent few thousand IDs of each feed.
type Feed struct {
	// Name tells feeds apart, and is what Host.PollFeed takes.
	Name string
	// Poll runs on a background goroutine, so state that it shares with the update loop needs a
	// lock. The host never runs two polls of one feed at once. It returns everything the source
	// lists now, in the order to deliver it; listing events that earlier polls returned is
	// expected. An event whose ID an earlier poll returned is dropped. An event with no ID is never
	// dropped, so every poll after the first delivers it. The first poll only records what the
	// source lists and delivers nothing, and events that happened before the program started are
	// never delivered: one dated more than a few minutes before the first poll is dropped even
	// when its ID is new, such as that of a pull request that only now appears in the list.
	//
	// Poll may return events together with an error, such as the events of the repositories that
	// could be listed and the failure of the one that could not. The host delivers the events as
	// usual and shows the error on the boards of the plugin that added the feed. An error with no
	// events changes nothing else, so it never becomes the first poll, and the next poll is tried
	// at the Interval.
	Poll func() ([]Event, error)
	// Interval is how often to poll. Zero means the configured refresh_interval.
	Interval time.Duration
}
