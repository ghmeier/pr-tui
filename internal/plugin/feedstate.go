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

var stateDirectory = config.StateDirectory

var stateWriteDelay = 2 * time.Second

func stateFileName(kind, configurationPath string) string {
	absolute, err := filepath.Abs(configurationPath)
	if err != nil {
		absolute = configurationPath
	}
	digest := sha256.Sum256([]byte(absolute))
	return kind + "-" + hex.EncodeToString(digest[:])[:12] + ".json"
}

func stateFilePath(kind, configurationPath string) (string, error) {
	directory, err := stateDirectory()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, stateFileName(kind, configurationPath)), nil
}

type feedRecord struct {
	LastPollStart time.Time `json:"last_poll_start"`
	Seen          []string  `json:"seen"`
}

type feedStateDocument struct {
	Feeds map[string]feedRecord `json:"feeds"`
}

type stateWriter struct {
	write     func()
	writing   sync.Mutex
	mutex     sync.Mutex
	unwritten bool
}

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

type feedStateFile struct {
	path    string
	mutex   sync.Mutex
	records map[string]feedRecord
	writer  stateWriter
}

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

func (m *Model) rememberFeeds(configurationPath string) {
	if len(m.feeds) == 0 {
		return
	}
	m.feedFile = openFeedStateFile(configurationPath)
	if m.feedFile == nil {
		return
	}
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

func (file *feedStateFile) record(name string) (feedRecord, bool) {
	file.mutex.Lock()
	defer file.mutex.Unlock()
	record, found := file.records[name]
	return record, found
}

func (file *feedStateFile) has(name string) bool {
	_, found := file.record(name)
	return found
}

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
