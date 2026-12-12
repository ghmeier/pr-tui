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

const transcriptTail = 2 << 20

var (
	pullRequestPattern = regexp.MustCompile(`github\.com/([A-Za-z0-9][A-Za-z0-9._-]*)/([A-Za-z0-9._-]+)/pull/(\d+)`)
	documentPattern    = regexp.MustCompile(`\.apl/([A-Za-z0-9_-]+)/([A-Za-z0-9._-]+\.md)`)
)

type transcript struct {
	directory, branch string
	lastActive        time.Time
	pullRequests      []agentsessions.PullRequestReference
	documents         []string
}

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

func (entry transcriptEntry) mentionedText() string {
	if entry.Type == "pr-link" {
		return entry.PullRequestLink
	}
	return entry.conversationText()
}

// The name of a transcript's directory follows an undocumented rule, so the file is found by session id.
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

var openTranscript = os.Open

func scanTranscript(cache *discoveryCache, sessionID string) (transcript, error) {
	path, err := findTranscript(cache, sessionID)
	if err != nil {
		return transcript{}, err
	}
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
