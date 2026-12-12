package plugin

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// RestoreRows decodes rows that the host saved, for a board whose Restore is set to
// RestoreRows[Row] with its own row type.
func RestoreRows[T Row](saved []byte) ([]Row, error) {
	var decoded []T
	if err := json.Unmarshal(saved, &decoded); err != nil {
		return nil, err
	}
	rows := make([]Row, len(decoded))
	for index, row := range decoded {
		rows[index] = row
	}
	return rows, nil
}

// RestoreValues decodes column values that the host saved, for a column whose Restore is set to
// RestoreValues[Value] with the type of the values its fetches deliver.
func RestoreValues[T any](saved []byte) (map[string]any, error) {
	var decoded map[string]T
	if err := json.Unmarshal(saved, &decoded); err != nil {
		return nil, err
	}
	values := make(map[string]any, len(decoded))
	for key, value := range decoded {
		values[key] = value
	}
	return values, nil
}

// savedBoardsDocument is the content of the boards state file, with an entry for each board that
// has been saved, keyed by board name.
type savedBoardsDocument struct {
	Boards map[string]savedBoard `json:"boards"`
}

// savedBoard is what is remembered of one board: when its rows were loaded, the rows as the
// board's Restore reads them, and the values of each column that has a Restore, keyed by the
// column's header.
type savedBoard struct {
	LoadedAt time.Time                  `json:"loaded_at"`
	Rows     json.RawMessage            `json:"rows"`
	Columns  map[string]json.RawMessage `json:"columns,omitempty"`
}

// boardSnapshot is a board's rows and column values at one moment, kept until a write encodes them.
// The rows are never changed by the host, and the maps are copies, so a snapshot is safe to read
// on a background goroutine.
type boardSnapshot struct {
	loadedAt time.Time
	rows     []Row
	columns  map[string]map[string]any
}

// savedBoardsFile holds the boards' saved state and writes it to disk. Writes run on background
// goroutines one at a time, and each writes the latest snapshots, so the order the commands that
// start them run in does not matter and a burst of changes is written by few of them.
type savedBoardsFile struct {
	path string
	// entries are the encoded boards, as read from the file and as last written. Only a write,
	// which holds writing, touches them after the file is opened.
	entries map[string]savedBoard
	writing sync.Mutex

	mutex     sync.Mutex
	snapshots map[string]boardSnapshot
	// unwritten is true while the snapshots hold something the file does not.
	unwritten bool
}

// openSavedBoardsFile finds the boards state file of the configuration file and reads the entries
// in it. It returns nil when the state directory is unknown, and a file without entries when the
// file is missing or cannot be understood.
func openSavedBoardsFile(configurationPath string) *savedBoardsFile {
	path, err := stateFilePath("boards", configurationPath)
	if err != nil {
		return nil
	}
	file := &savedBoardsFile{path: path, entries: map[string]savedBoard{}, snapshots: map[string]boardSnapshot{}}
	text, err := os.ReadFile(path)
	if err != nil {
		return file
	}
	var document savedBoardsDocument
	if err := json.Unmarshal(text, &document); err == nil {
		maps.Copy(file.entries, document.Boards)
	}
	return file
}

// remember replaces the snapshot of the named board and returns a command that writes the file.
func (file *savedBoardsFile) remember(name string, snapshot boardSnapshot) tea.Cmd {
	file.mutex.Lock()
	file.snapshots[name] = snapshot
	file.unwritten = true
	file.mutex.Unlock()
	return func() tea.Msg {
		file.writeIfUnwritten()
		return nil
	}
}

// writeIfUnwritten encodes the snapshots and writes the file, unless the file already has them.
// It encodes without holding the lock that the update loop takes, so saving never waits for the
// disk. An encode or write failure is ignored, because the next change writes again.
func (file *savedBoardsFile) writeIfUnwritten() {
	file.writing.Lock()
	defer file.writing.Unlock()
	file.mutex.Lock()
	if !file.unwritten {
		file.mutex.Unlock()
		return
	}
	file.unwritten = false
	snapshots := maps.Clone(file.snapshots)
	clear(file.snapshots)
	file.mutex.Unlock()

	for name, snapshot := range snapshots {
		if entry, encoded := encodeBoard(snapshot); encoded {
			file.entries[name] = entry
		}
	}
	_ = writeAtomically(file.path, savedBoardsDocument{Boards: file.entries})
}

// encodeBoard encodes a snapshot, and reports false when its rows do not encode.
func encodeBoard(snapshot boardSnapshot) (savedBoard, bool) {
	rows, err := json.Marshal(snapshot.rows)
	if err != nil {
		return savedBoard{}, false
	}
	entry := savedBoard{LoadedAt: snapshot.loadedAt, Rows: rows}
	for header, values := range snapshot.columns {
		encoded, err := json.Marshal(values)
		if err != nil {
			continue
		}
		if entry.Columns == nil {
			entry.Columns = map[string]json.RawMessage{}
		}
		entry.Columns[header] = encoded
	}
	return entry, true
}

// entry returns what is saved of the named board.
func (file *savedBoardsFile) entry(name string) (savedBoard, bool) {
	file.writing.Lock()
	defer file.writing.Unlock()
	entry, found := file.entries[name]
	return entry, found
}

// rememberBoards is, with rememberFeeds, what the interactive program does that Model does not: it
// shows the rows that boards with a Restore saved last time, and starts saving them from now on.
func (m *Model) rememberBoards(configurationPath string) {
	if !slices.ContainsFunc(m.boards, func(board *boardState) bool { return board.spec.Restore != nil }) {
		return
	}
	m.boardsFile = openSavedBoardsFile(configurationPath)
	if m.boardsFile == nil {
		return
	}
	// The program ends without waiting for a write that is still pending, so the last one is made
	// here.
	m.shutdowns = append(m.shutdowns, m.boardsFile.writeIfUnwritten)
	for _, board := range m.boards {
		if board.spec.Restore == nil {
			continue
		}
		if entry, found := m.boardsFile.entry(board.spec.Name); found {
			board.restore(entry)
		}
	}
}

// restore shows the saved rows and column values. A saved entry that does not decode, as one from
// an older version may not, leaves the board as if nothing was saved. A column whose values do not
// decode is left to load.
func (board *boardState) restore(entry savedBoard) {
	rows, err := board.spec.Restore(entry.Rows)
	if err != nil || len(rows) == 0 {
		return
	}
	keys := map[string]bool{}
	for _, row := range rows {
		keys[row.Key()] = true
	}
	for index, column := range board.spec.Columns {
		saved, found := entry.Columns[column.Header]
		if column.Restore == nil || !found {
			continue
		}
		values, err := column.Restore(saved)
		if err != nil {
			continue
		}
		for key, value := range values {
			if keys[key] {
				board.data[index][key] = value
				board.restoredValues[index][key] = true
			}
		}
	}
	board.loaded = rows
	board.restoredAt = entry.LoadedAt
	board.rowsChanged()
}

// snapshot copies what a save needs from the board.
func (board *boardState) snapshot() boardSnapshot {
	snapshot := boardSnapshot{loadedAt: board.loadedAt, rows: board.loaded, columns: map[string]map[string]any{}}
	for index, column := range board.spec.Columns {
		if column.Restore != nil {
			snapshot.columns[column.Header] = maps.Clone(board.data[index])
		}
	}
	return snapshot
}

// save returns the command that writes the board's rows and column values, or nil when the board
// is not saved.
func (m *Model) save(index int) tea.Cmd {
	board := m.boards[index]
	if m.boardsFile == nil || board.spec.Restore == nil || !board.loadedWhole {
		return nil
	}
	return m.boardsFile.remember(board.spec.Name, board.snapshot())
}
