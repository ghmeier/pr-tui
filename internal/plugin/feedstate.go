package plugin

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/config"
)

// stateDirectory is where the host keeps what feeds remember between runs. Tests replace it.
var stateDirectory = config.StateDirectory

// feedStateFileName is the file inside the state directory.
const feedStateFileName = "feeds.json"

// feedRecord is what is remembered of one feed: when its last successful poll started, and the
// event IDs it had seen by then.
type feedRecord struct {
	LastPollStart time.Time `json:"last_poll_start"`
	Seen          []string  `json:"seen"`
}

// feedStateDocument is the content of the state file, with the records keyed by feed name.
type feedStateDocument struct {
	Feeds map[string]feedRecord `json:"feeds"`
}

// feedStateFile holds the records of every feed and writes them to disk. Writes run on background
// goroutines, and each writes the latest records, so the order they run in does not matter.
type feedStateFile struct {
	path    string
	mutex   sync.Mutex
	records map[string]feedRecord
}

// openFeedStateFile finds the state file and reads the records in it. It returns nil when the
// state directory is unknown, and a file without records when the file is missing or cannot be
// understood, so a feed without a record starts as if it had never run.
func openFeedStateFile() *feedStateFile {
	directory, err := stateDirectory()
	if err != nil {
		return nil
	}
	file := &feedStateFile{path: filepath.Join(directory, feedStateFileName), records: map[string]feedRecord{}}
	text, err := os.ReadFile(file.path)
	if err != nil {
		return file
	}
	var document feedStateDocument
	if err := json.Unmarshal(text, &document); err == nil {
		maps.Copy(file.records, document.Feeds)
	}
	return file
}

// rememberFeeds is the one thing the interactive program does that Model does not: it reads what
// the feeds saved last time and starts saving them from now on.
func (m *Model) rememberFeeds() {
	if len(m.feeds) == 0 {
		return
	}
	m.feedFile = openFeedStateFile()
	if m.feedFile == nil {
		return
	}
	for _, feed := range m.feeds {
		record, found := m.feedFile.record(feed.spec.Name)
		if !found {
			continue
		}
		for _, id := range record.Seen {
			feed.seen.add(id)
		}
		feed.restored = true
		feed.lastPollStart = record.LastPollStart
	}
}

// record returns what is remembered of the named feed.
func (file *feedStateFile) record(name string) (feedRecord, bool) {
	file.mutex.Lock()
	defer file.mutex.Unlock()
	record, found := file.records[name]
	return record, found
}

// has reports whether anything is remembered of the named feed.
func (file *feedStateFile) has(name string) bool {
	_, found := file.record(name)
	return found
}

// remember replaces the record of the named feed and returns a command that writes all records.
// The slice inside the record must not change afterwards. A failed write is ignored, because
// remembering is a convenience and the next change writes again.
func (file *feedStateFile) remember(name string, record feedRecord) tea.Cmd {
	file.mutex.Lock()
	file.records[name] = record
	file.mutex.Unlock()
	return func() tea.Msg {
		file.mutex.Lock()
		defer file.mutex.Unlock()
		_ = writeAtomically(file.path, feedStateDocument{Feeds: file.records})
		return nil
	}
}

// writeAtomically replaces the file in one step, so a program that stops half way through leaves
// the old content and not a torn file.
func writeAtomically(path string, document feedStateDocument) error {
	text, err := json.Marshal(document)
	if err != nil {
		return err
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(directory, feedStateFileName+".*")
	if err != nil {
		return err
	}
	_, err = temporary.Write(text)
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temporary.Name(), path)
	}
	if err != nil {
		os.Remove(temporary.Name())
	}
	return err
}
