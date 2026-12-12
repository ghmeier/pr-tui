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
	effectMessage struct {
		board  int
		effect Effect
	}
	actionMessage struct {
		board    int
		rowKey   string
		fallback Row
		key      string
	}
	offerMessage struct {
		board  int
		rowKey string
		label  string
		value  any
	}
	commandFinishedMessage struct {
		board         int
		err           error
		refresh       bool
		refreshRow    Row
		successNotice string
		after         tea.Cmd
		offered       any
	}
	rowReloadedMessage struct {
		board      int
		generation int
		key        string
		row        Row
		err        error
		keepNotice bool
	}
	refreshTickMessage struct {
		board      int
		generation int
	}
)

type question struct {
	board   int
	effect  Effect
	offered any
}

type tab struct {
	title   string
	boards  []int
	focused int
}

type Model struct {
	boards          []*boardState
	tabs            []tab
	active          int
	screens         []Screen
	screenBoards    []int
	refreshInterval time.Duration
	startTimer      func(board, generation int, delay time.Duration) tea.Cmd
	feeds           []*feedState
	startFeedTimer  func(feed, generation int, delay time.Duration) tea.Cmd
	feedFile        *feedStateFile
	boardsFile      *savedBoardsFile
	now             func() time.Time
	width           int
	height          int
	mode            mode
	question        string
	asked           question
	waiting         []question
	choice          *Choice
	choiceTyped     string
	choiceCursor    int
	clicks          ui.Clicks
	textCommand     []string
	events          *eventHub
	tools           *toolHub
	shutdowns       []func()
	serving         bool
	toolNotice      string
}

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

func (host *Host) InteractiveModel() (*Model, error) {
	if len(host.boards) == 0 {
		return nil, fmt.Errorf("%s: no enabled plugin adds a board; add one to plugins", host.path)
	}
	model := host.Model()
	model.rememberFeeds(host.path)
	model.rememberBoards(host.path)
	return model, nil
}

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

func (m *Model) focus(index int) {
	m.active = index
	m.tabs[m.boards[index].tab].focused = index
}

func (m *Model) moveFocus(step int) {
	boards := m.tabs[m.currentTab()].boards
	next := slices.Index(boards, m.active) + step
	if next >= 0 && next < len(boards) {
		m.focus(boards[next])
	}
}

func (m *Model) switchTab(step int) tea.Cmd {
	next := (m.currentTab() + step + len(m.tabs)) % len(m.tabs)
	m.active = m.tabs[next].focused
	commands := []tea.Cmd{m.startScreens(next)}
	for _, index := range m.tabs[next].boards {
		commands = append(commands, m.loadWhenDue(index))
	}
	return tea.Batch(commands...)
}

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

func (m *Model) Shutdown() {
	for _, shutdown := range m.shutdowns {
		shutdown()
	}
}

func (m *Model) Init() tea.Cmd {
	if m.startTimer == nil {
		m.startTimer = startRefreshTimer
	}
	if m.startFeedTimer == nil {
		m.startFeedTimer = startFeedTimer
	}
	commands := append([]tea.Cmd{m.RefreshAll()}, m.pollAllFeeds()...)
	if len(m.events.handlers) > 0 {
		commands = append(commands, m.listenForEvents())
	}
	if m.serving {
		commands = append(commands, m.listenForToolCalls())
	}
	return tea.Batch(commands...)
}

func (m *Model) RefreshAll() tea.Cmd {
	commands := make([]tea.Cmd, len(m.boards), len(m.boards)+1)
	for index := range m.boards {
		commands[index] = m.load(index)
	}
	commands = append(commands, m.startScreens(m.currentTab()))
	return tea.Batch(commands...)
}

type timerSeries struct{ newest int }

func (series *timerSeries) restart() int {
	series.newest++
	return series.newest
}

func (series *timerSeries) isNewest(generation int) bool { return generation == series.newest }

func startRefreshTimer(board, generation int, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg { return refreshTickMessage{board: board, generation: generation} })
}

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

func (m *Model) ageOf(board *boardState) time.Duration {
	if board.finishedAt.IsZero() {
		return math.MaxInt64
	}
	return m.now().Sub(board.finishedAt)
}

func (m *Model) scheduleRefresh(index int, delay time.Duration) tea.Cmd {
	if m.startTimer == nil {
		return nil
	}
	board := m.boards[index]
	return m.startTimer(index, board.timers.restart(), delay)
}

func (m *Model) refreshDue(message refreshTickMessage) tea.Cmd {
	if !m.boards[message.board].timers.isNewest(message.generation) {
		return nil
	}
	return m.loadWhenDue(message.board)
}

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

func (m *Model) reloadRow(index int, row Row, keepNotice bool) tea.Cmd {
	generation := m.boards[index].loadGeneration
	reload := m.boards[index].spec.Reload
	return func() tea.Msg {
		reloaded, err := reload(row)
		return rowReloadedMessage{board: index, generation: generation, key: row.Key(), row: reloaded, err: err, keepNotice: keepNotice}
	}
}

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

func (m *Model) finishLoad(index int, rows []Row, generation int) []tea.Cmd {
	board := m.boards[index]
	board.clearNotice()
	events := board.changesOfLoad(board.loaded, rows, m.now())
	board.baselined = true
	board.loaded = rows
	board.rowsGeneration = generation
	board.loadedAt = m.now()
	keys := map[string]bool{}
	for _, row := range rows {
		keys[row.Key()] = true
	}
	for _, values := range board.data {
		for key := range values {
			if !keys[key] {
				board.forgetData(key)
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

func (m *Model) finishRowReload(message rowReloadedMessage) []tea.Cmd {
	board := m.boards[message.board]
	position := slices.IndexFunc(board.loaded, func(row Row) bool { return row.Key() == message.key })
	if position < 0 {
		return nil
	}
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

func (m *Model) reloadAfterEffect(index int, row Row, keepNotice bool) tea.Cmd {
	if row != nil && m.boards[index].spec.Reload != nil && !m.boards[index].loading {
		return m.reloadRow(index, row, keepNotice)
	}
	return m.requestLoad(index)
}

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

func screenTyping(screen Screen) bool {
	typing, canType := screen.(Typing)
	return canType && typing.Typing()
}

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

func (m *Model) runActionWithoutRow(key string) tea.Cmd {
	for _, action := range m.current().spec.Actions {
		if action.WithoutRow && action.Takes == "" && action.Key == key {
			return m.applyEffect(question{board: m.active, effect: action.Run(m.selectionWithoutRow(m.active))})
		}
	}
	return nil
}

func (m *Model) selectionWithoutRow(index int) Selection {
	return Selection{Data: func(string) any { return nil }, boardIndex: index}
}

func (m *Model) runBoardAction(index int, selection Selection, key string) tea.Cmd {
	for _, action := range m.boards[index].spec.Actions {
		if _, applies := action.LabelOf(selection); action.Takes == "" && action.Key == key && applies {
			return m.applyEffect(question{board: index, effect: action.Run(selection)})
		}
	}
	return nil
}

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

func (m *Model) asking() bool {
	return m.mode == confirmMode || m.mode == choiceMode
}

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

func (m *Model) ask(asked question) {
	m.asked = asked
	if asked.effect.Choice != nil {
		m.mode, m.choice = choiceMode, asked.effect.Choice
		m.choiceTyped, m.choiceCursor = "", 0
		return
	}
	m.mode, m.question = confirmMode, asked.effect.Confirm
}

func (m *Model) answered(asked question) tea.Cmd {
	command := m.applyEffect(asked)
	m.askNextWaiting()
	return command
}

func (m *Model) askNextWaiting() {
	if m.asking() || len(m.waiting) == 0 {
		return
	}
	next := m.waiting[0]
	m.waiting = m.waiting[1:]
	m.ask(next)
}

func (m *Model) startCommand(index int, run func() error, finished commandFinishedMessage) tea.Cmd {
	m.boards[index].running++
	return func() tea.Msg {
		finished.board = index
		finished.err = run()
		return finished
	}
}

func (m *Model) copyToClipboard(index int, text, successNotice string, offered any) tea.Cmd {
	return m.startCommand(index, func() error { return shell.WriteClipboard(text) },
		commandFinishedMessage{successNotice: successNotice, offered: offered})
}

func copiedNotice(text string) string {
	if lineCount := strings.Count(text, "\n") + 1; lineCount > 1 {
		return fmt.Sprintf("Copied %d lines", lineCount)
	}
	return "Copied " + text
}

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
