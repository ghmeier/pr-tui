package pullrequests

import (
	"flag"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/config"
	"github.com/ghmeier/pr-tui/internal/plugin"
)

const pluginName = "pull_requests"

const BoardName = pluginName

func init() {
	plugin.Register(&pullRequestsPlugin{})
}

type pullRequestsPlugin struct {
	repositories []string
	showBots     bool
	now          func() time.Time
}

func (*pullRequestsPlugin) Name() string { return pluginName }

func (*pullRequestsPlugin) Description() string {
	return "the board of open pull requests, with diffs, comments, and actions; needs the provider's repositories, such as [github] repositories."
}

func (pullRequests *pullRequestsPlugin) Flags(flags *flag.FlagSet) {
	flags.Func("repo", "start with only this repository selected, as a name or owner/name (repeatable)", func(value string) error {
		pullRequests.repositories = append(pullRequests.repositories, value)
		return nil
	})
	flags.BoolVar(&pullRequests.showBots, "bots", false, "start on bot-authored pull requests")
}

type pullRequestBoard struct {
	provider   Provider
	settings   boardSettings
	editor     config.Editor
	reviewTeam string
	diffs      *diffCache
	members    *teamMemberCache
	reviews    *pendingReviews
	host       *plugin.Host
}

func (pullRequests *pullRequestsPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section, host.ResolvePath)
	if err != nil {
		return err
	}
	provider, err := NewProvider(settings.ProviderName, host.Section)
	if err != nil {
		return err
	}
	selected, err := resolveRepositories(provider.Repositories(), pullRequests.repositories)
	if err != nil {
		return plugin.UsageError(err)
	}
	board := &pullRequestBoard{
		provider:   provider,
		settings:   settings,
		editor:     host.Editor(),
		reviewTeam: provider.ReviewTeam(),
		diffs:      newDiffCache(),
		members:    newTeamMemberCache(pullRequests.now),
		reviews:    newPendingReviews(),
		host:       host,
	}
	for _, tool := range board.tools() {
		host.AddTool(tool)
	}
	host.AddChecksOf(provider)
	host.AddChecksOf(board)
	host.AddBoard(plugin.Board{
		Name:    BoardName,
		Title:   "Pull requests",
		RowNoun: "open pull requests",
		Load:    board.load,
		Reload:  board.reload,
		Restore: board.restoreRows,
		Section: board.section(),
		Changes: pullRequestChanges,
		Columns: board.columns(),
		Actions: board.actions(),
		Facets:  board.facets(selected, pullRequests.showBots),
	})
	host.AddFeed(plugin.Feed{Name: BoardName, Poll: board.pollTimeline})
	host.Subscribe(reportHowPullRequestsLeft(host, provider))
	return nil
}

func (board *pullRequestBoard) pollTimelineSoon() tea.Cmd {
	return board.host.PollFeed(BoardName)
}

func (board *pullRequestBoard) reload(row plugin.Row) (plugin.Row, error) {
	previous := row.(Row)
	pr, open, err := board.provider.PullRequest(previous.PullRequest)
	if err != nil {
		return nil, err
	}
	if !open {
		board.diffs.forget(previous.PullRequest)
		return nil, nil
	}
	return board.newRow(pr, previous.Viewer, previous.TeamMembers), nil
}

func (board *pullRequestBoard) newRow(pr PullRequest, viewer string, teamMembers []string) Row {
	row := Row{
		PullRequest: pr,
		Viewer:      viewer,
		TeamMembers: teamMembers,
		Checkout:    filepath.Join(board.settings.CloneRoot, pr.Repository.Name),
	}
	row.AgentsMayChange = board.settings.agentsMayChange(row)
	return row
}

func (board *pullRequestBoard) restoreRows(saved []byte) ([]plugin.Row, error) {
	restored, err := plugin.RestoreRows[Row](saved)
	if err != nil {
		return nil, err
	}
	rows := make([]plugin.Row, len(restored))
	for index, row := range restored {
		previous := row.(Row)
		rows[index] = board.newRow(previous.PullRequest, previous.Viewer, previous.TeamMembers)
	}
	return rows, nil
}

func (board *pullRequestBoard) load() ([]plugin.Row, error) {
	waitForMembers := board.loadTeamMembers()
	pullRequests, viewer, err := board.provider.PullRequests()
	membersByOwner := waitForMembers()
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(pullRequests, func(first, second PullRequest) int { return second.UpdatedAt.Compare(first.UpdatedAt) })
	board.diffs.retainOnly(pullRequests)
	rows := make([]plugin.Row, len(pullRequests))
	for index, pr := range pullRequests {
		rows[index] = board.newRow(pr, viewer, membersByOwner[strings.ToLower(pr.Repository.Owner)])
	}
	return inStackOrder(rows), nil
}

func (board *pullRequestBoard) section() func(plugin.Row) int {
	if len(board.settings.Order) == 0 {
		return nil
	}
	return board.settings.section
}

func (board *pullRequestBoard) loadTeamMembers() func() map[string][]string {
	var owners []string
	var repositories []Repository
	if board.reviewTeam != "" {
		for _, repository := range board.provider.Repositories() {
			owner := strings.ToLower(repository.Owner)
			if !slices.Contains(owners, owner) {
				owners = append(owners, owner)
				repositories = append(repositories, repository)
			}
		}
	}
	listed := make([][]string, len(owners))
	var group sync.WaitGroup
	for index, repository := range repositories {
		group.Go(func() {
			owner := owners[index]
			if logins, remembered := board.members.lookup(owner); remembered {
				listed[index] = logins
			} else {
				logins, err := board.provider.TeamMembers(repository)
				if err == nil {
					listed[index] = logins
				}
				board.members.remember(owner, listed[index])
			}
		})
	}
	return func() map[string][]string {
		group.Wait()
		membersByOwner := make(map[string][]string, len(owners))
		for index, owner := range owners {
			membersByOwner[owner] = listed[index]
		}
		return membersByOwner
	}
}
