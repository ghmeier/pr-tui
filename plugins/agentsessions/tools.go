package agentsessions

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// EventSessionReply is the kind of the event that the reply tool publishes, which a session sends
// to answer a message it got from prs.
const EventSessionReply = "session_reply"

// replyLineProvider ends every message it sends with how the session can answer, for the case that
// prs serves tools and the session has them added.
type replyLineProvider struct {
	Provider
}

func (provider replyLineProvider) Send(session Session, message string) error {
	return provider.Provider.Send(session, strings.TrimRight(message, "\n")+"\n\n"+answerLine(session.Name))
}

// answerLine tells a session how to answer prs.
func answerLine(sessionName string) string {
	return fmt.Sprintf("To answer, call the prs tool reply with session %q. "+
		"Do not answer with SendMessage: this message came through a relay that has already exited, and sessions with names like prs-… are unrelated. "+
		"If you do not have the prs reply tool, tell the user your answer instead.", sessionName)
}

func tools(host *plugin.Host, provider Provider) []plugin.Tool {
	return []plugin.Tool{
		{
			Name:        "list_sessions",
			Description: "Lists the live agent sessions: id, name, repository, branch, status, when each was last active, the pull requests each has mentioned, and the apl documents, as paths within .apl.",
			ReadOnly:    true,
			Run: func(plugin.ToolCall) plugin.ToolResult {
				return plugin.ToolResult{Command: func() (any, error) { return listSessions(provider) }}
			},
		},
		{
			Name:        "message_session",
			Description: "Sends a message to a live agent session, by the id that list_sessions reports.",
			Input:       messageSessionInput{},
			Run: func(call plugin.ToolCall) plugin.ToolResult {
				input := call.Arguments.(messageSessionInput)
				return plugin.ToolResult{Command: func() (any, error) { return messageSession(provider, input) }}
			},
		},
		{
			Name:        "reply",
			Description: "Answers a message that prs sent to this session. It shows the answer in prs, where the person and any watching agent see it.",
			Input:       replyInput{},
			Run: func(call plugin.ToolCall) plugin.ToolResult {
				return publishReply(host, call.Arguments.(replyInput))
			},
		},
	}
}

// sessionSummary is one session in the list an agent reads.
type sessionSummary struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Repository   string    `json:"repository"`
	Branch       string    `json:"branch"`
	Status       Status    `json:"status"`
	LastActive   time.Time `json:"last_active"`
	PullRequests []string  `json:"pull_requests"`
	Documents    []string  `json:"documents"`
}

func listSessions(provider Provider) (any, error) {
	sessions, err := provider.Sessions()
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(sessions, func(first, second Session) int { return second.LastActive.Compare(first.LastActive) })
	summaries := make([]sessionSummary, len(sessions))
	for index, session := range sessions {
		mentioned := make([]string, len(session.PullRequests))
		for position, reference := range session.PullRequests {
			mentioned[position] = fmt.Sprintf("%s#%d", reference.Repository, reference.Number)
		}
		summaries[index] = sessionSummary{
			ID: session.ID, Name: session.Name, Repository: session.Repository, Branch: session.Branch,
			Status: session.Status, LastActive: session.LastActive, PullRequests: mentioned, Documents: append([]string{}, session.Documents...),
		}
	}
	return summaries, nil
}

type messageSessionInput struct {
	SessionID string `json:"session_id" jsonschema:"the id of the session, as list_sessions reports it"`
	Message   string `json:"message" jsonschema:"what to tell the session"`
}

func messageSession(provider Provider, input messageSessionInput) (any, error) {
	if strings.TrimSpace(input.Message) == "" {
		return nil, fmt.Errorf("the message is empty")
	}
	sessions, err := provider.Sessions()
	if err != nil {
		return nil, err
	}
	position := slices.IndexFunc(sessions, func(session Session) bool { return session.ID == input.SessionID })
	if position < 0 {
		return nil, fmt.Errorf("there is no live session with the id %q; list_sessions has the live ones", input.SessionID)
	}
	if err := provider.Send(sessions[position], input.Message); err != nil {
		return nil, err
	}
	return map[string]any{"sent_to": sessions[position].Name}, nil
}

type replyInput struct {
	Session     string `json:"session" jsonschema:"your session name, as the message that asked for the reply gave it"`
	Message     string `json:"message" jsonschema:"the answer"`
	PullRequest string `json:"pull_request,omitempty" jsonschema:"the URL of the pull request the answer is about, if any"`
}

// publishReply turns a reply into an event, which shows the first line and keeps all of it.
func publishReply(host *plugin.Host, input replyInput) plugin.ToolResult {
	message := strings.TrimSpace(input.Message)
	if input.Session == "" || message == "" {
		return plugin.ToolError(fmt.Errorf("a reply needs a session and a message"))
	}
	detail := message
	if input.PullRequest != "" {
		detail += "\n\nPull request: " + input.PullRequest
	}
	host.Publish(plugin.Event{Board: pluginName, Kind: EventSessionReply, Summary: input.Session + ": " + ui.FirstLineOfText(message), Detail: detail})
	return plugin.ToolResult{Value: map[string]any{"published": true}}
}
