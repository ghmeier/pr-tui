package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/plugins/agentsessions"
)

// transcriptTail is how much of the end of a transcript is read. A long session's transcript can
// be many megabytes, and what it mentioned last matters most.
const transcriptTail = 2 << 20

var (
	pullRequestPattern = regexp.MustCompile(`github\.com/([A-Za-z0-9][A-Za-z0-9._-]*)/([A-Za-z0-9._-]+)/pull/(\d+)`)
	documentPattern    = regexp.MustCompile(`\.apl/([A-Za-z0-9_-]+)/([A-Za-z0-9._-]+\.md)`)
)

// transcript is what the end of a session's transcript says about the session.
type transcript struct {
	directory, branch string
	lastActive        time.Time
	pullRequests      []agentsessions.PullRequestReference
	documents         []string
}

// transcriptEntry is the part of a transcript line that the scan reads.
type transcriptEntry struct {
	Type      string `json:"type"`
	Directory string `json:"cwd"`
	Branch    string `json:"gitBranch"`
	Timestamp string `json:"timestamp"`
	// IsVirtual and IsMeta mark entries that Claude Code wrote itself rather than the conversation.
	IsVirtual       bool   `json:"isVirtual"`
	IsMeta          bool   `json:"isMeta"`
	PullRequestLink string `json:"prUrl"`
	Message         struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// conversationText is what the person and the assistant said in the entry. Tool calls and tool
// results are left out because they carry whatever a tool listed, not what the session is about.
func (entry transcriptEntry) conversationText() string {
	if (entry.Type != "user" && entry.Type != "assistant") || entry.IsVirtual || entry.IsMeta {
		return ""
	}
	var text string
	if json.Unmarshal(entry.Message.Content, &text) == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(entry.Message.Content, &blocks) != nil {
		return ""
	}
	var said []string
	for _, block := range blocks {
		if block.Type == "text" {
			said = append(said, block.Text)
		}
	}
	return strings.Join(said, "\n")
}

// mentionedText is the text of the entry that counts as the session mentioning something.
func (entry transcriptEntry) mentionedText() string {
	if entry.Type == "pr-link" {
		return entry.PullRequestLink
	}
	return entry.conversationText()
}

// findTranscript locates the file by its session id, because the name of the directory it is in
// is derived from the session's directory by a rule that is not documented.
func findTranscript(cache *discoveryCache, sessionID string) (string, error) {
	if path, found := cache.path(sessionID); found {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	home, err := homeDirectory()
	if err != nil {
		return "", err
	}
	matches, err := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", sessionID+".jsonl"))
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		return "", errors.New("no transcript")
	}
	cache.rememberPath(sessionID, matches[0])
	return matches[0], nil
}

// openTranscript opens a transcript for reading. Tests replace it to count the reads.
var openTranscript = os.Open

// scanTranscript reads the transcript again only when its size or modification time differs from
// the last scan, because a session that is waiting for input does not change its file.
func scanTranscript(cache *discoveryCache, sessionID string) (transcript, error) {
	path, err := findTranscript(cache, sessionID)
	if err != nil {
		return transcript{}, err
	}
	// The file is measured before it is read, so an append during the read makes the next listing
	// read again instead of trusting a scan that missed it.
	before, err := os.Stat(path)
	if err != nil {
		return transcript{}, err
	}
	if scanned, found := cache.scan(path, before.Size(), before.ModTime()); found {
		return scanned, nil
	}
	scanned, err := readTranscript(path)
	if err != nil {
		return transcript{}, err
	}
	cache.rememberScan(path, before.Size(), before.ModTime(), scanned)
	return scanned, nil
}

func readTranscript(path string) (transcript, error) {
	file, err := openTranscript(path)
	if err != nil {
		return transcript{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return transcript{}, err
	}
	reader := bufio.NewReader(file)
	if info.Size() > transcriptTail {
		if _, err := file.Seek(info.Size()-transcriptTail, io.SeekStart); err != nil {
			return transcript{}, err
		}
		reader.Reset(file)
		// The tail starts inside a line, which cannot be read as an entry. When no whole line follows
		// it, there is nothing to read, and an error keeps that empty result out of the cache so
		// that the next listing tries again.
		_, skipErr := reader.ReadBytes('\n')
		if skipErr == nil {
			_, skipErr = reader.Peek(1)
		}
		if skipErr != nil {
			return transcript{}, fmt.Errorf("the last %d bytes of the transcript hold no whole line: %w", transcriptTail, skipErr)
		}
	}

	var scanned transcript
	var pullRequests []agentsessions.PullRequestReference
	var documents []string
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var entry transcriptEntry
			if json.Unmarshal(line, &entry) == nil {
				scanned.read(entry)
				mentioned := entry.mentionedText()
				pullRequests = append(pullRequests, pullRequestsIn(mentioned)...)
				documents = append(documents, documentsIn(mentioned)...)
			}
		}
		if err != nil {
			break
		}
	}
	scanned.pullRequests = latestFirst(pullRequests)
	scanned.documents = latestFirst(documents)
	return scanned, nil
}

// read takes what one entry says about the session's directory, branch, and activity. Entries
// are in the order they happened, so the last one that has a directory is the newest.
func (scanned *transcript) read(entry transcriptEntry) {
	if entry.Directory != "" {
		scanned.directory, scanned.branch = entry.Directory, entry.Branch
	}
	if stamp, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err == nil && stamp.After(scanned.lastActive) {
		scanned.lastActive = stamp
	}
}

func pullRequestsIn(text string) []agentsessions.PullRequestReference {
	var found []agentsessions.PullRequestReference
	for _, match := range pullRequestPattern.FindAllStringSubmatch(text, -1) {
		if number, err := strconv.Atoi(match[3]); err == nil {
			found = append(found, agentsessions.PullRequestReference{Repository: match[1] + "/" + match[2], Number: number})
		}
	}
	return found
}

func documentsIn(text string) []string {
	var found []string
	for _, match := range documentPattern.FindAllStringSubmatch(text, -1) {
		found = append(found, match[1]+"/"+match[2])
	}
	return found
}

// latestFirst reverses mentions that are in the order they were made and keeps the latest
// mention of each.
func latestFirst[Mention comparable](mentions []Mention) []Mention {
	seen := map[Mention]bool{}
	var latest []Mention
	for index := len(mentions) - 1; index >= 0; index-- {
		if !seen[mentions[index]] {
			seen[mentions[index]] = true
			latest = append(latest, mentions[index])
		}
	}
	return latest
}
