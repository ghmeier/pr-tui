package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/config"
)

// stateDirectory is where the host keeps what feeds and boards remember between runs. Tests
// replace it.
var stateDirectory = config.StateDirectory

// stateWriteDelay is how long a write waits after a change, so that a burst of changes, such as
// the values of many column fetches arriving one after another, is written once. Tests replace it.
var stateWriteDelay = 2 * time.Second

// stateFileName names the state file of a kind in a configuration file. Each configuration has its
// own, so that two configurations with feeds or boards of the same name do not read or overwrite
// each other's records.
func stateFileName(kind, configurationPath string) string {
	absolute, err := filepath.Abs(configurationPath)
	if err != nil {
		absolute = configurationPath
	}
	digest := sha256.Sum256([]byte(absolute))
	return kind + "-" + hex.EncodeToString(digest[:])[:12] + ".json"
}

// stateFilePath is where the state file of a kind in a configuration file lives. It fails when the
// state directory is unknown.
func stateFilePath(kind, configurationPath string) (string, error) {
	directory, err := stateDirectory()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, stateFileName(kind, configurationPath)), nil
}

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

// stateWriter writes a state file from background goroutines. Writes run one at a time and each
// writes the latest state, so the order the commands that start them run in does not matter and a
// burst of changes is written by few of them.
type stateWriter struct {
	// write saves the latest state. It runs with writing held.
	write   func()
	writing sync.Mutex
	mutex   sync.Mutex
	// unwritten is true while the state holds something the file does not.
	unwritten bool
}

// changed records that the state changed and returns a command that writes it after stateWriteDelay,
// by when later changes have usually been recorded too, and the first command to wake finds nothing
// left for the others. The state must be updated before it is called.
func (writer *stateWriter) changed() tea.Cmd {
	writer.mutex.Lock()
	writer.unwritten = true
	writer.mutex.Unlock()
	return func() tea.Msg {
		time.Sleep(stateWriteDelay)
		writer.writeIfUnwritten()
		return nil
	}
}

// writeIfUnwritten writes the state unless the file already has it.
func (writer *stateWriter) writeIfUnwritten() {
	writer.writing.Lock()
	defer writer.writing.Unlock()
	writer.mutex.Lock()
	unwritten := writer.unwritten
	writer.unwritten = false
	writer.mutex.Unlock()
	if unwritten {
		writer.write()
	}
}

// feedStateFile holds the records of every feed and writes them to disk.
type feedStateFile struct {
	path    string
	mutex   sync.Mutex
	records map[string]feedRecord
	writer  stateWriter
}

// openFeedStateFile finds the state file of the configuration file and reads the records in it. It returns nil when the
// state directory is unknown, and a file without records when the file is missing or cannot be
// understood, so a feed without a record starts as if it had never run.
func openFeedStateFile(configurationPath string) *feedStateFile {
	path, err := stateFilePath("feeds", configurationPath)
	if err != nil {
		return nil
	}
	file := &feedStateFile{path: path, records: map[string]feedRecord{}}
	file.writer.write = file.write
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
func (m *Model) rememberFeeds(configurationPath string) {
	if len(m.feeds) == 0 {
		return
	}
	m.feedFile = openFeedStateFile(configurationPath)
	if m.feedFile == nil {
		return
	}
	// The program ends without waiting for a write that is still pending, so the last one is made
	// here.
	m.shutdowns = append(m.shutdowns, m.feedFile.writer.writeIfUnwritten)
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
	return file.writer.changed()
}

func (file *feedStateFile) write() {
	file.mutex.Lock()
	records := maps.Clone(file.records)
	file.mutex.Unlock()
	_ = writeAtomically(file.path, feedStateDocument{Feeds: records})
}

// writeAtomically replaces the file in one step, so a program that stops half way through leaves
// the old content and not a torn file.
func writeAtomically(path string, document any) error {
	text, err := json.Marshal(document)
	if err != nil {
		return err
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(directory, filepath.Base(path)+".*")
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
