// Package claude is the agent session provider for Claude Code. It is the only place in the
// agent sessions plugin that runs claude or reads its files under ~/.claude.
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
		return provider{relayModel: settings.RelayModel, toolServerURL: settings.ToolServerURL, cache: newDiscoveryCache(), recent: &recentListing{}}, nil
	})
}

// homeDirectory is where the transcripts live under. Tests replace it.
var homeDirectory = os.UserHomeDir

type provider struct {
	relayModel    string
	toolServerURL string
	// cache is shared by every copy of the provider, so that each listing builds on the last.
	cache *discoveryCache
	// recent is shared like cache, so that boards that refresh together list the sessions once. A nil
	// recent lists every time.
	recent *recentListing
}

// agent is one entry of what "claude agents --json" prints. A session that runs in the
// background reports a state instead of a status.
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

// listingLifetime is how long a listing of the sessions is reused. Listing runs a separate program
// that takes about as long as a refresh, and several boards ask at each refresh.
const listingLifetime = 5 * time.Second

// recentListing is the last successful listing of the sessions and when it was made.
type recentListing struct {
	// mutex is held while listing, so that callers that arrive together share one run.
	mutex    sync.Mutex
	sessions []agentsessions.Session
	listedAt time.Time
	// now is the clock the lifetime is measured by. Tests replace it; nil means time.Now.
	now func() time.Time
}

func (recent *recentListing) clock() time.Time {
	if recent.now != nil {
		return recent.now()
	}
	return time.Now()
}

// Sessions lists the live sessions, reusing a listing made a few seconds ago. Each caller gets its
// own slice, because callers sort it.
func (provider provider) Sessions() ([]agentsessions.Session, error) {
	recent := provider.recent
	if recent == nil {
		return provider.listSessions()
	}
	recent.mutex.Lock()
	defer recent.mutex.Unlock()
	if !recent.listedAt.IsZero() && recent.clock().Sub(recent.listedAt) < listingLifetime {
		return slices.Clone(recent.sessions), nil
	}
	sessions, err := provider.listSessions()
	if err != nil {
		return nil, err
	}
	recent.sessions, recent.listedAt = sessions, recent.clock()
	return slices.Clone(sessions), nil
}

// listSessions lists the live sessions. Reading each session's transcript is independent of the
// others, so they are read at the same time.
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

// describe adds what the transcript says to what the listing says, and returns the directory the
// session's repository was looked up from. A session whose transcript cannot be found or read is
// still listed, with only what the listing says.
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

// repositoryName is the base name of the checkout that owns the directory, which is the main
// checkout when the directory is in a worktree. It is empty outside a git repository. Only a name
// that was found is remembered, because a directory that is not a repository now may become one.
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

// StartCommand starts an interactive session, which shows in the list of sessions once it is
// running. The prompt follows --, so a prompt that starts with a dash is not read as a flag.
func (provider) StartCommand(name, prompt string) []string {
	return []string{"claude", "--name", name, "--", prompt}
}

// relayName is what the recipient sees as the sender. It must not start with a name a real session
// has, or an answer sent to the name by prefix lands in that session instead.
const relayName = "prs board relay (answer with the prs reply tool)"

// relayTimeout is how long a relay may run, so that a hung one cannot leave the tool call waiting.
const relayTimeout = 5 * time.Minute

// relayInstructions replace Claude Code's own system prompt, so a send costs few tokens.
const relayInstructions = "You relay one message. Call SendMessage once, with to set to the Recipient and message set to " +
	"everything after Message:, unchanged. Then reply with only the word sent, or the error SendMessage returned."

// Send hands the message to a one-shot Claude Code run whose only tool is SendMessage, because
// Claude Code has no command that sends one. A session is addressed by its name, so a name that
// two live sessions share cannot be sent to, which is why the sessions are listed afresh here and
// not taken from a reused listing. The run's prompt goes on standard input, because
// the lists that --tools and --allowed-tools take would swallow a prompt given as an argument.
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
