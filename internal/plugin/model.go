package plugin

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/internal/ui"
)

type mode int

const (
	boardMode mode = iota
	filterMode
	confirmMode
	choiceMode
)

type (
	// The generation of a load orders it among the loads of its board, so that a result that
	// arrives after a newer one can be recognised and dropped.
	loadedMessage struct {
		board      int
		generation int
		rows       []Row
		err        error
	}
	columnLoadedMessage struct {
		board  int
		origin fetchOrigin
		column int
		values map[string]any
		err    error
	}
	// effectMessage asks the host to carry out an effect for a board, as an action's effect
	// would be.
	effectMessage struct {
		board  int
		effect Effect
	}
	// actionMessage asks the host to run a board's action as if its key was pressed on the row.
	actionMessage struct {
		board    int
		rowKey   string
		fallback Row
		key      string
	}
	// offerMessage asks the host to run a board's action that takes a value, for that value.
	offerMessage struct {
		board  int
		rowKey string
		label  string
		value  any
	}
	commandFinishedMessage struct {
		board   int
		err     error
		refresh bool
		// refreshRow is the row to reload when the command succeeds, or nil.
		refreshRow Row
		// successNotice is shown when the command succeeds without a refresh.
		successNotice string
		// after is started when the command succeeds.
		after tea.Cmd
		// offered is the value of the offered action that the command came from, or nil.
		offered any
	}
	// rowReloadedMessage carries the reloaded version of one row, or nil in row when the row no
	// longer belongs on the board. The generation is the board's load generation when the
	// reload started.
	rowReloadedMessage struct {
		board      int
		generation int
		key        string
		row        Row
		err        error
		// keepNotice is set when no command was running for the reload, so there is no
		// in-progress notice to clear and the effect's own notice stays.
		keepNotice bool
	}
	// refreshTickMessage is the refresh timer of one board going off. It is ignored when the
	// board has started a newer timer since.
	refreshTickMessage struct {
		board      int
		generation int
	}
)

// question is an effect that asks a choice or a confirmation, with the board it is for and the
// value of the offered action it came from, if any.
type question struct {
	board   int
	effect  Effect
	offered any
}

// tab is a group of boards drawn side by side, with the one that has the focus.
type tab struct {
	title   string
	boards  []int
	focused int
}

// Model is the root Bubble Tea model: the boards with their tabs, and the screens above them.
type Model struct {
	boards []*boardState
	tabs   []tab
	// active is the board with the focus, which also says which tab is shown.
	active  int
	screens []Screen
	// screenBoards is the board each open screen was opened for, parallel to screens.
	screenBoards    []int
	refreshInterval time.Duration
	// startTimer returns a command that delivers the board's refresh tick after the delay. It is
	// nil until Init sets it, so a model that is only driven by messages in a test starts no real
	// timers. Tests that watch the timers set it themselves before Init.
	startTimer func(board, generation int, delay time.Duration) tea.Cmd
	// feeds are the polled event sources, and startFeedTimer is to them what startTimer is to the
	// boards.
	feeds          []*feedState
	startFeedTimer func(feed, generation int, delay time.Duration) tea.Cmd
	// feedFile is where the feeds' records are saved. It is nil unless rememberFeeds switched it on
	// and there is a state directory.
	feedFile *feedStateFile
	// boardsFile is where the rows of the boards that can restore them are saved. It is nil unless
	// rememberBoards switched it on and there is a state directory.
	boardsFile *savedBoardsFile
	// now is the clock that decides how old a board's data is. Tests replace it.
	now      func() time.Time
	width    int
	height   int
	mode     mode
	question string
	// asked is the question that is open, whether it is a confirmation or a choice.
	asked question
	// waiting are the questions that arrived while another one was open, in the order they
	// arrived. Each is asked once the open one has been answered.
	waiting []question
	choice  *Choice
	// choiceTyped and choiceCursor are the text typed into a menu choice and the position of its
	// cursor among the options that match it.
	choiceTyped  string
	choiceCursor int
	// clicks recognises a double click on a cell.
	clicks ui.Clicks
	// textCommand is the command that writes text beside prs. Empty means RunEditor.
	textCommand []string
	events      *eventHub
	tools       *toolHub
	shutdowns   []func()
	// serving is true once ServeTools has a server running, which is when calls can arrive.
	serving bool
	// toolNotice says why the tools are not served when they were meant to be, and stays on the
	// status line because it is a mistake in the configuration or the machine.
	toolNotice string
}

// Model builds the interactive program for the boards the plugins registered. It neither reads
// nor writes the state that feeds and boards keep between runs, which only InteractiveModel
// switches on, so that printing once and driving a model from a test leave the state directory
// alone.
func (host *Host) Model() *Model {
	model := &Model{refreshInterval: host.file.RefreshInterval, now: time.Now, width: 120, height: 30, textCommand: host.file.Editor.TextCommand, events: host.events, tools: newToolHub(host), shutdowns: host.shutdowns}
	for index, spec := range host.boards {
		next := &boardState{
			spec:           spec,
			owner:          host.boardOwners[index],
			index:          index,
			data:           make([]map[string]any, len(spec.Columns)),
			dataOrigins:    make([]map[string]fetchOrigin, len(spec.Columns)),
			restoredValues: make([]map[string]bool, len(spec.Columns)),
		}
		for column := range next.data {
			next.data[column] = map[string]any{}
			next.dataOrigins[column] = map[string]fetchOrigin{}
			next.restoredValues[column] = map[string]bool{}
		}
		for _, facet := range spec.Facets {
			next.facets = append(next.facets, newFacetState(facet))
		}
		next.tab = model.tabFor(spec, index)
		model.boards = append(model.boards, next)
	}
	for _, added := range host.feeds {
		model.feeds = append(model.feeds, &feedState{spec: added.feed, plugin: added.plugin})
	}
	host.model = model
	return model
}

// InteractiveModel builds the model for the interactive program, which has nothing to show without
// a board, so it is an error when no enabled plugin registered one.
func (host *Host) InteractiveModel() (*Model, error) {
	if len(host.boards) == 0 {
		return nil, fmt.Errorf("%s: no enabled plugin adds a board; add one to plugins", host.path)
	}
	model := host.Model()
	model.rememberFeeds(host.path)
	model.rememberBoards(host.path)
	return model, nil
}

// tabFor finds the tab the board at the given index belongs in, adding the board to it. A
// board that names a tab joins the first tab with that title, and any other board gets a tab of
// its own.
func (m *Model) tabFor(spec Board, index int) int {
	if spec.Tab != "" {
		for position := range m.tabs {
			if m.tabs[position].title == spec.Tab {
				m.tabs[position].boards = append(m.tabs[position].boards, index)
				return position
			}
		}
	}
	title := cmp.Or(spec.Tab, spec.Title)
	m.tabs = append(m.tabs, tab{title: title, boards: []int{index}, focused: index})
	return len(m.tabs) - 1
}

func (m *Model) current() *boardState {
	return m.boards[m.active]
}

func (m *Model) currentTab() int {
	return m.current().tab
}

// focus gives a board the focus, and its tab remembers that.
func (m *Model) focus(index int) {
	m.active = index
	m.tabs[m.boards[index].tab].focused = index
}

// moveFocus moves the focus to the neighbouring board of the same tab, and stops at the ends.
func (m *Model) moveFocus(step int) {
	boards := m.tabs[m.currentTab()].boards
	next := slices.Index(boards, m.active) + step
	if next >= 0 && next < len(boards) {
		m.focus(boards[next])
	}
}

// switchTab shows the next or previous tab, wrapping around, with the board that had its focus.
// The boards of the tab catch up on what they missed while it was hidden.
func (m *Model) switchTab(step int) tea.Cmd {
	next := (m.currentTab() + step + len(m.tabs)) % len(m.tabs)
	m.active = m.tabs[next].focused
	commands := []tea.Cmd{m.startScreens(next)}
	for _, index := range m.tabs[next].boards {
		commands = append(commands, m.loadWhenDue(index))
	}
	return tea.Batch(commands...)
}

// startScreens makes the screen of each screen pane of the tab that has none yet, and returns the
// commands that start them. A screen is made once, the first time its tab is shown.
func (m *Model) startScreens(tabIndex int) tea.Cmd {
	var commands []tea.Cmd
	for _, index := range m.tabs[tabIndex].boards {
		board := m.boards[index]
		if board.spec.Screen == nil || board.screen != nil {
			continue
		}
		board.screen = board.spec.Screen(m.selectionWithoutRow(index))
		commands = append(commands, board.screen.Init())
	}
	return tea.Batch(commands...)
}

// Shutdown runs the functions that plugins registered with Host.OnShutdown. Call it once, on the
// goroutine that ran the program, after the interface has ended.
func (m *Model) Shutdown() {
	for _, shutdown := range m.shutdowns {
		shutdown()
	}
}

// Init loads every board. Each board then schedules its own next load when its load finishes.
func (m *Model) Init() tea.Cmd {
	if m.startTimer == nil {
		m.startTimer = startRefreshTimer
	}
	if m.startFeedTimer == nil {
		m.startFeedTimer = startFeedTimer
	}
	// Without subscribers nothing would handle what the listener returns, and a model that is driven
	// only by its commands, as in a test, would wait on it forever.
	commands := append([]tea.Cmd{m.RefreshAll()}, m.pollAllFeeds()...)
	if len(m.events.handlers) > 0 {
		commands = append(commands, m.listenForEvents())
	}
	if m.serving {
		commands = append(commands, m.listenForToolCalls())
	}
	return tea.Batch(commands...)
}

// RefreshAll reloads every board, and makes the screens of the tab that is shown.
func (m *Model) RefreshAll() tea.Cmd {
	commands := make([]tea.Cmd, len(m.boards), len(m.boards)+1)
	for index := range m.boards {
		commands[index] = m.load(index)
	}
	commands = append(commands, m.startScreens(m.currentTab()))
	return tea.Batch(commands...)
}

// timerSeries numbers the timers of one board or feed. Only the newest one counts, so a board or
// feed never has two timers that matter.
type timerSeries struct{ newest int }

// restart makes every earlier timer out of date and returns the generation of the new one.
func (series *timerSeries) restart() int {
	series.newest++
	return series.newest
}

func (series *timerSeries) isNewest(generation int) bool { return generation == series.newest }

func startRefreshTimer(board, generation int, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg { return refreshTickMessage{board: board, generation: generation} })
}

// delayOf is how long the board waits after a load before the next one. A board that is quick
// only while something is in progress is quick only then, and a board that is not on screen
// waits at least the configured interval.
func (m *Model) delayOf(board *boardState) time.Duration {
	delay := m.refreshInterval
	if board.spec.RefreshInterval > 0 && (board.spec.Busy == nil || board.spec.Busy(board.rows)) {
		delay = board.spec.RefreshInterval
	}
	if board.tab != m.currentTab() {
		delay = max(delay, m.refreshInterval)
	}
	return delay
}

// ageOf is how long ago the board's newest load finished. A board that has not finished one
// is as old as can be.
func (m *Model) ageOf(board *boardState) time.Duration {
	if board.finishedAt.IsZero() {
		return math.MaxInt64
	}
	return m.now().Sub(board.finishedAt)
}

// scheduleRefresh starts the board's next timer, which makes any earlier timer of the board
// out of date.
func (m *Model) scheduleRefresh(index int, delay time.Duration) tea.Cmd {
	if m.startTimer == nil {
		return nil
	}
	board := m.boards[index]
	return m.startTimer(index, board.timers.restart(), delay)
}

// refreshDue handles a board's timer going off. A timer that has been replaced does nothing.
func (m *Model) refreshDue(message refreshTickMessage) tea.Cmd {
	if !m.boards[message.board].timers.isNewest(message.generation) {
		return nil
	}
	return m.loadWhenDue(message.board)
}

// loadWhenDue loads the board if its data is older than its delay, and otherwise waits out the
// rest of the delay. A board that is loading does nothing.
func (m *Model) loadWhenDue(index int) tea.Cmd {
	board := m.boards[index]
	if board.loading || board.spec.Screen != nil {
		return nil
	}
	if age, delay := m.ageOf(board), m.delayOf(board); age < delay {
		return m.scheduleRefresh(index, delay-age)
	}
	return m.load(index)
}

// requestLoad loads the board, unless a load is running, in which case it asks for one more when
// that load finishes. So a board never has two loads at once, and what was asked for after the
// running load started is still fetched.
func (m *Model) requestLoad(index int) tea.Cmd {
	board := m.boards[index]
	if board.loading {
		board.reloadAgain = true
		return nil
	}
	return m.load(index)
}

func (m *Model) load(index int) tea.Cmd {
	board := m.boards[index]
	if board.spec.Screen != nil {
		return nil
	}
	board.loadGeneration++
	board.loading = true
	generation := board.loadGeneration
	load := board.spec.Load
	return func() tea.Msg {
		rows, err := load()
		return loadedMessage{board: index, generation: generation, rows: rows, err: err}
	}
}

// reloadRow reloads one row of a board in the background.
func (m *Model) reloadRow(index int, row Row, keepNotice bool) tea.Cmd {
	generation := m.boards[index].loadGeneration
	reload := m.boards[index].spec.Reload
	return func() tea.Msg {
		reloaded, err := reload(row)
		return rowReloadedMessage{board: index, generation: generation, key: row.Key(), row: reloaded, err: err, keepNotice: keepNotice}
	}
}

// fetchCommands starts every column fetch of a board for the given rows, which came from the
// load of the given generation. The rows given to a column are a copy, because the fetches run
// while the board goes on changing.
func (m *Model) fetchCommands(index int, rows []Row, generation int) []tea.Cmd {
	board := m.boards[index]
	var commands []tea.Cmd
	for columnIndex, column := range board.spec.Columns {
		if column.Load == nil {
			continue
		}
		for _, fetch := range column.Load(slices.Clone(rows)) {
			board.fetchesStarted++
			origin := fetchOrigin{generation: generation, sequence: board.fetchesStarted}
			commands = append(commands, func() tea.Msg {
				values, err := fetch()
				return columnLoadedMessage{board: index, origin: origin, column: columnIndex, values: values, err: err}
			})
		}
	}
	return commands
}

// finishLoad shows freshly loaded rows and returns the commands that fetch their column data.
func (m *Model) finishLoad(index int, rows []Row, generation int) []tea.Cmd {
	board := m.boards[index]
	board.clearNotice()
	events := board.changesOfLoad(board.loaded, rows, m.now())
	board.baselined = true
	board.loaded = rows
	board.rowsGeneration = generation
	board.loadedAt = m.now()
	// Values for rows that are gone would only pile up.
	keys := map[string]bool{}
	for _, row := range rows {
		keys[row.Key()] = true
	}
	for column, values := range board.data {
		for key := range values {
			if !keys[key] {
				delete(values, key)
				delete(board.dataOrigins[column], key)
				delete(board.restoredValues[column], key)
			}
		}
	}
	board.rowsChanged()
	commands := m.fetchCommands(index, board.rows, generation)
	if deliver := m.deliver(events); deliver != nil {
		commands = append(commands, deliver)
	}
	return commands
}

// finishRowReload shows the reloaded version of one row, or drops the row when it no longer
// belongs on the board, and returns the commands that fetch the row's column data again.
func (m *Model) finishRowReload(message rowReloadedMessage) []tea.Cmd {
	board := m.boards[message.board]
	position := slices.IndexFunc(board.loaded, func(row Row) bool { return row.Key() == message.key })
	if position < 0 {
		return nil
	}
	// The slice is copied because the previous load handed it over and may still share it.
	board.loaded = slices.Clone(board.loaded)
	events := board.changesOfRow(board.loaded[position], message.row, m.now())
	if message.row == nil {
		board.loaded = slices.Delete(board.loaded, position, position+1)
		board.forgetData(message.key)
	} else {
		board.loaded[position] = message.row
	}
	board.rowsChanged()
	var commands []tea.Cmd
	if deliver := m.deliver(events); deliver != nil {
		commands = append(commands, deliver)
	}
	if message.row == nil {
		return commands
	}
	return append(commands, m.fetchCommands(message.board, []Row{message.row}, board.rowsGeneration)...)
}

func (m *Model) keepCursorVisible() {
	for index, board := range m.boards {
		board.cursor = max(0, min(board.cursor, len(board.visible)-1))
		if len(board.visible) == 0 {
			board.offset = 0
			continue
		}
		shown := m.paneOf(index)
		board.offset = offsetShowingRow(board.rowHeights(shown.width), board.cursor, board.offset, shown.tableRows())
	}
}

func (m *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	command := m.update(message)
	m.keepCursorVisible()
	return m, command
}

func (m *Model) update(message tea.Msg) tea.Cmd {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = message.Width, message.Height
	case effectMessage:
		return m.applyEffect(question{board: message.board, effect: message.effect})
	case editFinishedMessage:
		return m.finishEdit(message)
	case actionMessage:
		board := m.boards[message.board]
		row, found := board.rowWithKey(message.rowKey)
		if !found {
			row = message.fallback
		}
		return m.runBoardAction(message.board, board.selectionOf(row), message.key)
	case offerMessage:
		board := m.boards[message.board]
		row, found := board.rowWithKey(message.rowKey)
		if !found {
			board.notice = message.label + " no longer applies"
			return nil
		}
		return m.runBoardOffer(message.board, board.selectionOf(row), message.label, message.value)
	case loadedMessage:
		board := m.boards[message.board]
		commands := m.applyLoaded(message)
		// Only the newest load schedules the next one, so that a result overtaken by a newer
		// load does not start a second timer.
		if message.generation == board.loadGeneration {
			board.loading = false
			board.finishedAt = m.now()
			if board.reloadAgain {
				board.reloadAgain = false
				commands = append(commands, m.load(message.board))
			} else {
				commands = append(commands, m.scheduleRefresh(message.board, m.delayOf(board)))
			}
		}
		return tea.Batch(commands...)
	case rowReloadedMessage:
		board := m.boards[message.board]
		if message.generation < board.rowsGeneration {
			return nil
		}
		if message.err != nil {
			board.reportFailure("Refresh failed: " + ui.FirstLine(message.err))
			return nil
		}
		if !message.keepNotice {
			board.reportFinished("")
		}
		return tea.Batch(m.finishRowReload(message)...)
	case columnLoadedMessage:
		if message.err != nil {
			return nil
		}
		board := m.boards[message.board]
		events := board.storeColumnValues(message, m.now())
		board.arrange()
		board.applyFilters()
		return tea.Batch(m.deliver(events), m.save(message.board))
	case commandFinishedMessage:
		return tea.Batch(m.finishCommand(message), m.updateEveryScreen(CommandFinished{Err: message.err, Offered: message.offered}))
	case refreshTickMessage:
		return m.refreshDue(message)
	case publishedMessage:
		return m.deliverPublished(message)
	case pollFeedMessage:
		return m.requestPoll(message.feed)
	case feedPolledMessage:
		return m.feedPolled(message)
	case feedTickMessage:
		return m.feedDue(message)
	case toolCallsMessage:
		return m.runToolCalls(message)
	case toolFinishedMessage:
		return m.finishToolCall(message)
	case refreshBoardMessage:
		return m.requestLoad(message.board)
	case tea.MouseMsg:
		if len(m.screens) > 0 {
			if m.asking() {
				return nil
			}
			return m.updateTopScreen(message)
		}
		return m.handleMouse(message)
	case tea.KeyMsg:
		if message.String() == "ctrl+c" {
			return tea.Quit
		}
		m.dismissNotice()
		if len(m.screens) > 0 {
			// A screen may use q itself, so an answer gets every key but ctrl+c, q included.
			if m.asking() {
				return m.handleAnswerKey(message.String())
			}
			return m.updateTopScreen(message)
		}
		if m.current().screen != nil {
			return m.handleScreenPaneKey(message)
		}
		return m.handleKey(message.String())
	default:
		return m.updateEveryScreen(message)
	}
	return nil
}

// dismissNotice clears the notice of the board that a key press reaches, because the person has
// had the chance to read it. A board with a command running keeps its notice, which says that the
// command is still working, and so does a pending answer's board, whose notice is hidden anyway.
func (m *Model) dismissNotice() {
	if m.asking() {
		return
	}
	index := m.active
	if top := len(m.screens) - 1; top >= 0 {
		index = m.screenBoards[top]
	}
	m.boards[index].clearNotice()
}

// finishCommand shows the outcome of a command that an effect started, and starts the reload
// the effect asked for when the command succeeded.
func (m *Model) finishCommand(message commandFinishedMessage) tea.Cmd {
	board := m.boards[message.board]
	board.running--
	switch {
	case message.err != nil:
		board.reportFailure("Failed: " + ui.FirstLine(message.err))
		return nil
	case message.refresh || message.refreshRow != nil:
		return tea.Batch(m.reloadAfterEffect(message.board, message.refreshRow, false), message.after)
	}
	board.reportFinished(message.successNotice)
	return message.after
}

// reloadAfterEffect reloads the row when there is one and the board can reload a single row,
// and otherwise the whole board. A board that is loading gets a whole-board load after the running
// one instead, because that load read its rows before the effect and would otherwise replace the
// reloaded row with the old one.
func (m *Model) reloadAfterEffect(index int, row Row, keepNotice bool) tea.Cmd {
	if row != nil && m.boards[index].spec.Reload != nil && !m.boards[index].loading {
		return m.reloadRow(index, row, keepNotice)
	}
	return m.requestLoad(index)
}

// applyLoaded shows a load's rows, or its failure, unless a newer load's rows are already
// shown, and returns the commands that fetch the rows' column data. A load that fails but still
// returns rows shows them like any load, and then says it failed.
func (m *Model) applyLoaded(message loadedMessage) []tea.Cmd {
	board := m.boards[message.board]
	if message.generation < board.rowsGeneration {
		return nil
	}
	if message.err != nil && len(message.rows) == 0 {
		board.notice = "Refresh failed: " + ui.FirstLine(message.err)
		return nil
	}
	commands := m.finishLoad(message.board, message.rows, message.generation)
	board.loadedWhole = message.err == nil
	if message.err != nil {
		board.notice = "Refresh failed: " + ui.FirstLine(message.err)
		return commands
	}
	return append(commands, m.save(message.board))
}

func (m *Model) updateTopScreen(message tea.Msg) tea.Cmd {
	top := len(m.screens) - 1
	next, command := m.screens[top].Update(message)
	if next == nil {
		m.screens = m.screens[:top]
		m.screenBoards = m.screenBoards[:top]
	} else {
		m.screens[top] = next
	}
	return command
}

// handleScreenPaneKey routes a key while a screen pane has the focus. The screen gets every key
// except the ones that switch tabs and ctrl+c. While the screen is not typing, the keys that move
// the focus between panes and quit are the host's, as on a table; a typing screen gets them
// because it may type with them. An answer to a pending question gets every key instead, as it
// does over a full screen.
func (m *Model) handleScreenPaneKey(message tea.KeyMsg) tea.Cmd {
	key := message.String()
	if m.asking() {
		return m.handleAnswerKey(key)
	}
	switch key {
	case "tab":
		return m.switchTab(1)
	case "shift+tab":
		return m.switchTab(-1)
	}
	if !screenTyping(m.current().screen) {
		switch key {
		case "left", "h":
			m.moveFocus(-1)
			return nil
		case "right", "l":
			m.moveFocus(1)
			return nil
		case "q":
			return tea.Quit
		}
	}
	return m.updatePaneScreen(m.active, message)
}

// screenTyping is whether a screen is taking text.
func screenTyping(screen Screen) bool {
	typing, canType := screen.(Typing)
	return canType && typing.Typing()
}

// updatePaneScreen gives a key or mouse event to a board's screen pane. A screen that answers with
// nil stays in place, and the focus moves on to the next pane of the tab, wrapping around.
func (m *Model) updatePaneScreen(index int, message tea.Msg) tea.Cmd {
	board := m.boards[index]
	next, command := board.screen.Update(message)
	if next != nil {
		board.screen = next
		return command
	}
	boards := m.tabs[board.tab].boards
	m.focus(boards[(slices.Index(boards, index)+1)%len(boards)])
	return command
}

// updateEveryScreen delivers a message to each open screen, topmost first, because a message
// from a screen's background command may arrive after other screens were opened above it. Screen
// panes get it too, whether or not their tab is shown, and stay in place whatever they answer.
func (m *Model) updateEveryScreen(message tea.Msg) tea.Cmd {
	var commands []tea.Cmd
	for _, board := range m.boards {
		if board.screen == nil {
			continue
		}
		next, command := board.screen.Update(message)
		commands = append(commands, command)
		if next != nil {
			board.screen = next
		}
	}
	for index := len(m.screens) - 1; index >= 0; index-- {
		next, command := m.screens[index].Update(message)
		commands = append(commands, command)
		if next == nil {
			m.screens = slices.Delete(m.screens, index, index+1)
			m.screenBoards = slices.Delete(m.screenBoards, index, index+1)
		} else {
			m.screens[index] = next
		}
	}
	return tea.Batch(commands...)
}

// handleKey routes a key on the boards. Unlike on a screen, q quits here even while a question
// or status line choice is pending, because only a screen can have a use for q of its own. A menu
// choice takes q to type it.
func (m *Model) handleKey(key string) tea.Cmd {
	if key == "q" && !m.menuOpen() {
		return tea.Quit
	}
	switch m.mode {
	case filterMode:
		m.handleFilterMenuKey(key)
		return nil
	case confirmMode, choiceMode:
		return m.handleAnswerKey(key)
	}

	board := m.current()
	switch key {
	case "up", "k":
		board.cursor--
	case "down", "j":
		board.cursor++
	case "pgup":
		board.cursor -= m.tableRows()
	case "pgdown":
		board.cursor += m.tableRows()
	case "home":
		board.cursor = 0
	case "end":
		board.cursor = len(board.visible) - 1
	case "f":
		if len(board.facets) > 0 {
			m.mode = filterMode
		}
	case "r":
		return m.requestLoad(m.active)
	case "left", "h":
		m.moveFocus(-1)
	case "right", "l":
		m.moveFocus(1)
	case "tab":
		return m.switchTab(1)
	case "shift+tab":
		return m.switchTab(-1)
	default:
		return m.runAction(key)
	}
	return nil
}

func (m *Model) runAction(key string) tea.Cmd {
	selection, hasSelection := m.current().selection()
	if !hasSelection {
		return m.runActionWithoutRow(key)
	}
	return m.runBoardAction(m.active, selection, key)
}

// runActionWithoutRow runs the board's action with the key that may run on an empty board.
func (m *Model) runActionWithoutRow(key string) tea.Cmd {
	for _, action := range m.current().spec.Actions {
		if action.WithoutRow && action.Takes == "" && action.Key == key {
			return m.applyEffect(question{board: m.active, effect: action.Run(m.selectionWithoutRow(m.active))})
		}
	}
	return nil
}

// selectionWithoutRow is the selection of a board for something that is not about one of its rows.
func (m *Model) selectionWithoutRow(index int) Selection {
	return Selection{Data: func(string) any { return nil }, boardIndex: index}
}

// runBoardAction runs the board's action with the key on the selection, if it has one.
func (m *Model) runBoardAction(index int, selection Selection, key string) tea.Cmd {
	for _, action := range m.boards[index].spec.Actions {
		if _, applies := action.LabelOf(selection); action.Takes == "" && action.Key == key && applies {
			return m.applyEffect(question{board: index, effect: action.Run(selection)})
		}
	}
	return nil
}

// runBoardOffer runs the board's action that takes a value and has the label, if it applies to
// the selection, and otherwise says that it no longer does.
func (m *Model) runBoardOffer(index int, selection Selection, label string, value any) tea.Cmd {
	selection.Value = value
	for _, action := range selection.actions {
		if action.Takes != "" && action.Label == label && action.offeredFor(selection) {
			return m.applyEffect(question{board: index, effect: action.Run(selection), offered: value})
		}
	}
	m.boards[index].notice = label + " no longer applies"
	return nil
}

// asking says whether a confirmation or a choice is waiting for an answer.
func (m *Model) asking() bool {
	return m.mode == confirmMode || m.mode == choiceMode
}

// applyEffect asks the effect's choice or question first, if it has one, and otherwise carries
// it out. A question that arrives while another is open waits its turn, because replacing the
// open one would lose whatever its answer was going to do.
func (m *Model) applyEffect(asked question) tea.Cmd {
	if asked.effect.Choice == nil && asked.effect.Confirm == "" {
		return m.execute(asked)
	}
	if m.asking() {
		m.waiting = append(m.waiting, asked)
		return nil
	}
	m.ask(asked)
	return nil
}

// ask opens the effect's choice or, when it has none, its confirmation.
func (m *Model) ask(asked question) {
	m.asked = asked
	if asked.effect.Choice != nil {
		m.mode, m.choice = choiceMode, asked.effect.Choice
		m.choiceTyped, m.choiceCursor = "", 0
		return
	}
	m.mode, m.question = confirmMode, asked.effect.Confirm
}

// answered carries out the effect that an answer to a question led to, and then asks the next
// waiting question unless the effect asked a question of its own, which comes first because it
// belongs to the answer just given.
func (m *Model) answered(asked question) tea.Cmd {
	command := m.applyEffect(asked)
	m.askNextWaiting()
	return command
}

// askNextWaiting opens the oldest waiting question when nothing is open.
func (m *Model) askNextWaiting() {
	if m.asking() || len(m.waiting) == 0 {
		return
	}
	next := m.waiting[0]
	m.waiting = m.waiting[1:]
	m.ask(next)
}

// startCommand counts a command as running on a board until its finished message arrives. The
// message given is completed with the board and the command's error.
func (m *Model) startCommand(index int, run func() error, finished commandFinishedMessage) tea.Cmd {
	m.boards[index].running++
	return func() tea.Msg {
		finished.board = index
		finished.err = run()
		return finished
	}
}

// copyToClipboard writes the text to the clipboard on a background command, and shows the notice
// when that succeeds.
func (m *Model) copyToClipboard(index int, text, successNotice string, offered any) tea.Cmd {
	return m.startCommand(index, func() error { return shell.WriteClipboard(text) },
		commandFinishedMessage{successNotice: successNotice, offered: offered})
}

// copiedNotice names a copied text when it is one line, and otherwise how many lines it has.
func copiedNotice(text string) string {
	if lineCount := strings.Count(text, "\n") + 1; lineCount > 1 {
		return fmt.Sprintf("Copied %d lines", lineCount)
	}
	return "Copied " + text
}

// execute carries out an effect, with its confirmation already answered. The commands it starts
// finish with the offered value, when the effect came from an offered action.
func (m *Model) execute(asked question) tea.Cmd {
	index, effect, offered := asked.board, asked.effect, asked.offered
	var commands []tea.Cmd
	if effect.Notice != "" {
		m.boards[index].notice = effect.Notice
	}
	if effect.Edit != nil {
		return m.startEdit(index, effect.Edit)
	}
	if effect.Then != nil {
		commands = append(commands, effect.Then)
	}
	if effect.Copy != "" {
		successNotice := effect.Notice
		if successNotice == "" {
			successNotice = copiedNotice(effect.Copy)
		}
		commands = append(commands, m.copyToClipboard(index, effect.Copy, successNotice, offered))
	}
	if effect.Command == nil && (effect.Refresh || effect.RefreshRow != nil) {
		commands = append(commands, m.reloadAfterEffect(index, effect.RefreshRow, true))
	}
	if effect.Command == nil && effect.After != nil {
		commands = append(commands, effect.After)
	}
	if effect.Command != nil {
		commands = append(commands, m.startCommand(index, effect.Command,
			commandFinishedMessage{refresh: effect.Refresh, refreshRow: effect.RefreshRow, after: effect.After, offered: offered}))
	}
	if effect.Screen != nil {
		m.screens = append(m.screens, effect.Screen)
		m.screenBoards = append(m.screenBoards, index)
		commands = append(commands, effect.Screen.Init())
	}
	return tea.Batch(commands...)
}

// handleAnswerKey gives a key to the pending confirmation or choice.
func (m *Model) handleAnswerKey(key string) tea.Cmd {
	if m.mode == choiceMode {
		return m.handleChoiceKey(key)
	}
	return m.handleConfirmKey(key)
}

func (m *Model) handleChoiceKey(key string) tea.Cmd {
	if m.choice.Menu {
		return m.handleMenuKey(key)
	}
	if key == "esc" {
		return m.cancelChoice()
	}
	shown := m.choice.shownOptions()
	index := slices.IndexFunc(shown, func(option keyedOption) bool { return option.key == key })
	if index < 0 {
		return nil
	}
	choice, asked, picked := m.choice, m.asked, shown[index]
	m.closeChoice()
	return m.answered(question{board: asked.board, effect: choice.Pick(picked.label), offered: asked.offered})
}

func (m *Model) handleConfirmKey(key string) tea.Cmd {
	switch key {
	case "y", "enter":
		asked := m.asked
		m.closeConfirmation()
		if asked.effect.Notice == "" && asked.effect.Edit == nil && asked.effect.Command != nil {
			asked.effect.Notice = "Working…"
		}
		command := m.execute(asked)
		m.askNextWaiting()
		return command
	case "n", "esc":
		m.closeConfirmation()
		m.askNextWaiting()
	}
	return nil
}

func (m *Model) handleFilterMenuKey(key string) {
	board := m.current()
	switch key {
	case "f", "esc", "enter":
		m.mode = boardMode
		return
	}
	if handleFilterKey(board.facets, &board.menuCursor, key) {
		board.applyFilters()
	}
}
