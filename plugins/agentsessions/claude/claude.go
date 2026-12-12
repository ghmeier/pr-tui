package claude

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/internal/ui"
	"github.com/ghmeier/pr-tui/plugins/agentsessions"
)

func init() {
	agentsessions.RegisterProvider("claude", func(settings agentsessions.ProviderSettings) (agentsessions.Provider, error) {
		return provider{relayModel: settings.RelayModel, toolServerURL: settings.ToolServerURL, cache: newDiscoveryCache(), recent: newRecentListing()}, nil
	})
}

var homeDirectory = os.UserHomeDir

type provider struct {
	relayModel    string
	toolServerURL string
	cache         *discoveryCache
	recent        *recentListing
}

// A session that runs in the background reports a state instead of a status.
type agent struct {
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	Directory string `json:"cwd"`
	StartedAt int64  `json:"startedAt"`
	Status    string `json:"status"`
	State     string `json:"state"`
}

func listAgents() ([]agent, error) {
	output, err := shell.Run("claude", "agents", "--json")
	if err != nil {
		return nil, fmt.Errorf("listing Claude sessions: %w", err)
	}
	var agents []agent
	if err := json.Unmarshal(output, &agents); err != nil {
		return nil, fmt.Errorf("reading the list of Claude sessions: %w", err)
	}
	return agents, nil
}

func statusOf(entry agent) agentsessions.Status {
	switch cmp.Or(entry.Status, entry.State) {
	case "idle":
		return agentsessions.StatusIdle
	case "busy":
		return agentsessions.StatusBusy
	case "blocked":
		return agentsessions.StatusBlocked
	}
	return agentsessions.StatusUnknown
}

const listingLifetime = 5 * time.Second

type recentListing struct {
	mutex    sync.Mutex
	sessions []agentsessions.Session
	listedAt time.Time
	now      func() time.Time
}

func newRecentListing() *recentListing {
	return &recentListing{now: time.Now}
}

func (provider provider) Sessions() ([]agentsessions.Session, error) {
	recent := provider.recent
	if recent == nil {
		return provider.listSessions()
	}
	recent.mutex.Lock()
	defer recent.mutex.Unlock()
	if !recent.listedAt.IsZero() && recent.now().Sub(recent.listedAt) < listingLifetime {
		return slices.Clone(recent.sessions), nil
	}
	sessions, err := provider.listSessions()
	if err != nil {
		return nil, err
	}
	recent.sessions, recent.listedAt = sessions, recent.now()
	return slices.Clone(sessions), nil
}

func (provider provider) listSessions() ([]agentsessions.Session, error) {
	agents, err := listAgents()
	if err != nil {
		return nil, err
	}
	sessions := make([]agentsessions.Session, len(agents))
	directories := make([]string, len(agents))
	var group sync.WaitGroup
	for index, entry := range agents {
		group.Add(1)
		go func() {
			defer group.Done()
			sessions[index], directories[index] = provider.describe(entry)
		}()
	}
	group.Wait()

	liveSessions, liveDirectories := map[string]bool{}, map[string]bool{}
	for index, entry := range agents {
		liveSessions[entry.SessionID] = true
		liveDirectories[directories[index]] = true
	}
	provider.cache.retain(liveSessions, liveDirectories)
	return sessions, nil
}

func (provider provider) describe(entry agent) (agentsessions.Session, string) {
	started := time.UnixMilli(entry.StartedAt)
	session := agentsessions.Session{ID: entry.SessionID, Name: entry.Name, Status: statusOf(entry), LastActive: started}
	directory := entry.Directory
	if scan, err := scanTranscript(provider.cache, entry.SessionID); err == nil {
		session.Branch = scan.branch
		session.PullRequests = scan.pullRequests
		session.Documents = scan.documents
		if !scan.lastActive.IsZero() {
			session.LastActive = scan.lastActive
		}
		if scan.directory != "" {
			directory = scan.directory
		}
	}
	session.Repository = repositoryName(provider.cache, directory)
	return session, directory
}

func repositoryName(cache *discoveryCache, directory string) string {
	if directory == "" {
		return ""
	}
	if repository, found := cache.repository(directory); found {
		return repository
	}
	output, err := shell.RunIn(directory, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	repository := filepath.Base(filepath.Dir(strings.TrimSpace(string(output))))
	cache.rememberRepository(directory, repository)
	return repository
}

func (provider) StartCommand(name, prompt string) []string {
	return []string{"claude", "--name", name, "--", prompt}
}

// SendMessage matches names by prefix, so the relay's name must not start with a real session's name.
const relayName = "prs board relay (answer with the prs reply tool)"

const relayTimeout = 5 * time.Minute

const relayInstructions = "You relay one message. Call SendMessage once, with to set to the Recipient and message set to " +
	"everything after Message:, unchanged. Then reply with only the word sent, or the error SendMessage returned."

// Claude Code has no command that sends to a session, so a one-shot run whose only tool is SendMessage delivers it.
func (relay provider) Send(session agentsessions.Session, message string) error {
	agents, err := listAgents()
	if err != nil {
		return err
	}
	sharing := 0
	for _, entry := range agents {
		if entry.Name == session.Name {
			sharing++
		}
	}
	if sharing > 1 {
		return fmt.Errorf("Two Claude sessions are named %s; rename one with /rename", session.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), relayTimeout)
	defer cancel()
	// The prompt goes on standard input because --tools and --allowed-tools take lists that swallow an argument.
	output, err := shell.RunInWithInputContext(ctx, "", "Recipient: "+session.Name+"\nMessage:\n"+message,
		"claude", "-p", "--safe-mode", "--model", relay.relayModel, "--effort", "low", "--no-session-persistence",
		"--name", relayName, "--strict-mcp-config", "--tools=SendMessage", "--allowed-tools=SendMessage",
		"--output-format", "json", "--system-prompt", relayInstructions)
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the relay did not finish within %d minutes", int(relayTimeout.Minutes()))
	}
	if err != nil {
		return err
	}
	var outcome struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	if err := json.Unmarshal(output, &outcome); err != nil {
		return fmt.Errorf("the relay printed something unexpected: %s", ui.FirstLineOfText(string(output)))
	}
	result := strings.TrimSpace(outcome.Result)
	if outcome.IsError || !strings.EqualFold(strings.TrimRightFunc(result, unicode.IsPunct), "sent") {
		if result == "" {
			return errors.New("the relay did not say the message was sent")
		}
		return errors.New(result)
	}
	return nil
}
