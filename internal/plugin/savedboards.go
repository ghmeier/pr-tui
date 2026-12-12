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

const savedBoardsFormat = 1

type savedBoardsDocument struct {
	Format int                   `json:"format"`
	Boards map[string]savedBoard `json:"boards"`
}

type savedBoard struct {
	LoadedAt time.Time                  `json:"loaded_at"`
	Rows     json.RawMessage            `json:"rows"`
	Columns  map[string]json.RawMessage `json:"columns,omitempty"`
}

type boardSnapshot struct {
	loadedAt time.Time
	rows     []Row
	columns  map[string]map[string]any
}

type savedBoardsFile struct {
	path      string
	entries   map[string]savedBoard
	kept      map[string]bool
	mutex     sync.Mutex
	snapshots map[string]boardSnapshot
	writer    stateWriter
}

func openSavedBoardsFile(configurationPath string) *savedBoardsFile {
	path, err := stateFilePath("boards", configurationPath)
	if err != nil {
		return nil
	}
	file := &savedBoardsFile{path: path, entries: map[string]savedBoard{}, snapshots: map[string]boardSnapshot{}}
	file.writer.write = file.write
	text, err := os.ReadFile(path)
	if err != nil {
		return file
	}
	var document savedBoardsDocument
	if err := json.Unmarshal(text, &document); err == nil && document.Format == savedBoardsFormat {
		maps.Copy(file.entries, document.Boards)
	}
	return file
}

func (file *savedBoardsFile) remember(name string, snapshot boardSnapshot) tea.Cmd {
	file.mutex.Lock()
	file.snapshots[name] = snapshot
	file.mutex.Unlock()
	return file.writer.changed()
}

func (file *savedBoardsFile) write() {
	file.mutex.Lock()
	snapshots := maps.Clone(file.snapshots)
	clear(file.snapshots)
	file.mutex.Unlock()

	for name, snapshot := range snapshots {
		if entry, encoded := encodeBoard(snapshot); encoded {
			file.entries[name] = entry
		}
	}
	maps.DeleteFunc(file.entries, func(name string, _ savedBoard) bool { return !file.kept[name] })
	_ = writeAtomically(file.path, savedBoardsDocument{Format: savedBoardsFormat, Boards: file.entries})
}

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

func (m *Model) rememberBoards(configurationPath string) {
	if !slices.ContainsFunc(m.boards, func(board *boardState) bool { return board.spec.Restore != nil }) {
		return
	}
	m.boardsFile = openSavedBoardsFile(configurationPath)
	if m.boardsFile == nil {
		return
	}
	m.shutdowns = append(m.shutdowns, m.boardsFile.writer.writeIfUnwritten)
	m.boardsFile.kept = map[string]bool{}
	for _, board := range m.boards {
		if board.spec.Restore == nil {
			continue
		}
		m.boardsFile.kept[board.spec.Name] = true
		if entry, found := m.boardsFile.entries[board.spec.Name]; found {
			board.restore(entry)
		}
	}
}

func (board *boardState) restore(entry savedBoard) {
	rows, err := board.spec.Restore(entry.Rows)
	if err != nil || len(rows) == 0 {
		return
	}
	keys := map[string]bool{}
	for _, row := range rows {
		if row.Key() == "" || keys[row.Key()] {
			return
		}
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

func (board *boardState) snapshot() boardSnapshot {
	snapshot := boardSnapshot{loadedAt: board.loadedAt, rows: board.loaded, columns: map[string]map[string]any{}}
	for index, column := range board.spec.Columns {
		if column.Restore != nil {
			values := maps.Clone(board.data[index])
			for key := range board.restoredValues[index] {
				delete(values, key)
			}
			snapshot.columns[column.Header] = values
		}
	}
	return snapshot
}

func (m *Model) save(index int) tea.Cmd {
	board := m.boards[index]
	if m.boardsFile == nil || board.spec.Restore == nil || !board.loadedWhole {
		return nil
	}
	return m.boardsFile.remember(board.spec.Name, board.snapshot())
}
