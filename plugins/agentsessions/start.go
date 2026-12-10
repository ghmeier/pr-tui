package agentsessions

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/agentplans"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// startCooldown is how long a started session may take to show in the provider's list. Until
// then a second start would open a duplicate.
const startCooldown = 10 * time.Minute

// sessionStarter opens terminal windows with new sessions. The record of starts is written on the
// update loop when a call passes its checks, and a command removes its record when it fails, so
// it has a lock.
type sessionStarter struct {
	provider      Provider
	windowCommand []string
	now           func() time.Time

	mutex     sync.Mutex
	startedAt map[string]time.Time
}

func newSessionStarter(provider Provider, windowCommand []string, now func() time.Time) *sessionStarter {
	return &sessionStarter{provider: provider, windowCommand: windowCommand, now: now, startedAt: map[string]time.Time{}}
}

type startSessionInput struct {
	PullRequest string `json:"pull_request,omitempty" jsonschema:"the pull request's URL, as list_pull_requests reports it"`
	Repository  string `json:"repository,omitempty" jsonschema:"a repository name as the boards show it, such as gazebo; alone, or with file for a document"`
	File        string `json:"file,omitempty" jsonschema:"with repository: an apl document relative to .apl, as the agent plans board and read_document name it"`
	Prompt      string `json:"prompt" jsonschema:"what happened and what the session should do"`
}

// startTarget is what a session is started for, resolved from the tool's input to what the shared
// start path needs.
type startTarget struct {
	checkout    string
	sessionName string
	// subject is how a refusal names the target.
	subject string
	// introduction is the sentence of the session's prompt that says what prs started it for.
	introduction string
	// cooldownKey tells starts of the same target apart for the rule that spaces out starts.
	cooldownKey string
	result      map[string]any
	// worksOn is whether a live session already works on the target, or nil when no session can
	// be said to.
	worksOn func(Session) bool
}

func (starter *sessionStarter) tool() plugin.Tool {
	return plugin.Tool{
		Name:        "start_session",
		Description: "Opens a new terminal tab with an agent session for a pull request, an apl document, or a repository, in its checkout, when no live session works on it. Once it exists, use message_session instead.",
		Input:       startSessionInput{},
		Run:         starter.run,
	}
}

func refuseStart(format string, arguments ...any) plugin.ToolResult {
	return plugin.ToolError(fmt.Errorf(format+"; no session was started", arguments...))
}

func (starter *sessionStarter) run(call plugin.ToolCall) plugin.ToolResult {
	input := call.Arguments.(startSessionInput)
	if len(starter.windowCommand) == 0 {
		return refuseStart("set [%s] window_command to the command that opens a terminal window", pluginName)
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" {
		return refuseStart("the prompt is empty")
	}
	target, err := starter.resolve(call, input, prompt)
	if err != nil {
		return refuseStart("%v", err)
	}
	if startedAt, recent := starter.claim(target.cooldownKey); recent {
		return refuseStart("prs started a session for %s at %s, and it may still be starting", target.subject, startedAt.Format("15:04"))
	}
	return plugin.ToolResult{Command: func() (any, error) {
		result, err := starter.start(target, prompt)
		if err != nil {
			starter.release(target.cooldownKey)
		}
		return result, err
	}}
}

// resolve finds the board row that the input names and describes the session to start for it,
// or returns the refusal.
func (starter *sessionStarter) resolve(call plugin.ToolCall, input startSessionInput, prompt string) (startTarget, error) {
	switch {
	case input.PullRequest != "" && (input.Repository != "" || input.File != ""):
		return startTarget{}, errors.New("give either pull_request, or repository with an optional file, not both")
	case input.PullRequest != "":
		return pullRequestTarget(call, input.PullRequest)
	case input.Repository != "" && input.File != "":
		return documentTarget(call, input.Repository, input.File)
	case input.Repository != "":
		return starter.repositoryTarget(call, input.Repository, prompt)
	case input.File != "":
		return startTarget{}, errors.New("file needs a repository")
	default:
		return startTarget{}, errors.New("give a pull_request, a repository with a file, or a repository")
	}
}

func pullRequestTarget(call plugin.ToolCall, url string) (startTarget, error) {
	for _, toolRow := range call.Rows(pullrequests.BoardName) {
		row := toolRow.Row.(pullrequests.Row)
		if row.PullRequest.URL != url {
			continue
		}
		if !row.AgentsMayChange {
			return startTarget{}, fmt.Errorf("%s is outside the tiers agents may change: [pull_requests] agent_tiers does not include it", url)
		}
		pullRequest := row.PullRequest
		return startTarget{
			checkout:     row.Checkout,
			sessionName:  fmt.Sprintf("%s-%d", pullRequest.Repository.Name, pullRequest.Number),
			subject:      url,
			introduction: "for " + url,
			cooldownKey:  url,
			result:       map[string]any{"pull_request": url},
			worksOn:      func(session Session) bool { return worksOnPullRequest(session, pullRequest) },
		}, nil
	}
	return startTarget{}, fmt.Errorf("%s is not on the pull request board", url)
}

func documentTarget(call plugin.ToolCall, repository, file string) (startTarget, error) {
	for _, toolRow := range call.Rows(agentplans.BoardName) {
		row := toolRow.Row.(agentplans.Row)
		if row.Repository != repository || row.Doc.File != file {
			continue
		}
		subject := fmt.Sprintf(".apl/%s in %s", file, repository)
		return startTarget{
			checkout:     row.Checkout,
			sessionName:  repository + "-" + strings.TrimSuffix(filepath.Base(file), ".md"),
			subject:      subject,
			introduction: "for " + subject,
			cooldownKey:  repository + "/" + file,
			result:       map[string]any{"repository": repository, "file": file},
			worksOn:      func(session Session) bool { return worksOnDocument(session, row) },
		}, nil
	}
	return startTarget{}, fmt.Errorf("%s in %s is not on the agent plans board", file, repository)
}

func (starter *sessionStarter) repositoryTarget(call plugin.ToolCall, repository, prompt string) (startTarget, error) {
	checkout := ""
	known := map[string]bool{}
	for _, toolRow := range call.Rows(pullrequests.BoardName) {
		row := toolRow.Row.(pullrequests.Row)
		known[row.PullRequest.Repository.Name] = true
		if row.PullRequest.Repository.Name == repository && checkout == "" {
			checkout = row.Checkout
		}
	}
	for _, toolRow := range call.Rows(agentplans.BoardName) {
		row := toolRow.Row.(agentplans.Row)
		known[row.Repository] = true
		if row.Repository == repository && checkout == "" {
			checkout = row.Checkout
		}
	}
	if checkout == "" {
		names := slices.Sorted(maps.Keys(known))
		return startTarget{}, fmt.Errorf("no board has the repository %s; the repositories on the boards are %s", repository, strings.Join(names, ", "))
	}
	return startTarget{
		checkout:     checkout,
		sessionName:  repository + "-" + starter.now().Format("0102-1504"),
		subject:      repository,
		introduction: "in " + repository,
		cooldownKey:  repository + "\n" + prompt,
		result:       map[string]any{"repository": repository},
	}, nil
}

// claim records a start for the target now, unless one is recent. It records before the
// command runs, so a second call that comes in while the window opens is refused.
func (starter *sessionStarter) claim(key string) (recentStart time.Time, recent bool) {
	starter.mutex.Lock()
	defer starter.mutex.Unlock()
	now := starter.now()
	if startedAt, started := starter.startedAt[key]; started && now.Sub(startedAt) < startCooldown {
		return startedAt, true
	}
	starter.startedAt[key] = now
	return time.Time{}, false
}

// release forgets a start that did not happen, so that the next call may try again.
func (starter *sessionStarter) release(key string) {
	starter.mutex.Lock()
	defer starter.mutex.Unlock()
	delete(starter.startedAt, key)
}

func (starter *sessionStarter) start(target startTarget, prompt string) (any, error) {
	if target.worksOn != nil {
		sessions, err := starter.provider.Sessions()
		if err != nil {
			return nil, err
		}
		for _, session := range sessions {
			if target.worksOn(session) {
				return nil, fmt.Errorf("session %s (%s) already works on %s; use message_session with its id; no session was started", session.ID, session.Name, target.subject)
			}
		}
	}
	if info, err := os.Stat(target.checkout); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("the checkout %s does not exist; no session was started", target.checkout)
	}
	fullPrompt := fmt.Sprintf("%s\n\nThis session was started by prs %s. %s", prompt, target.introduction, answerLine(target.sessionName))
	commandLine := make([]string, 0, len(starter.windowCommand)+4)
	for _, argument := range starter.windowCommand {
		commandLine = append(commandLine, strings.ReplaceAll(argument, "{directory}", target.checkout))
	}
	commandLine = append(commandLine, starter.provider.StartCommand(target.sessionName, fullPrompt)...)
	if _, err := shell.Run(commandLine...); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("window_command did not return within %s; it must return once the window is open", shell.CommandTimeout)
		}
		return nil, fmt.Errorf("opening the window: %w", err)
	}
	result := maps.Clone(target.result)
	result["session_name"] = target.sessionName
	result["started"] = true
	return result, nil
}
