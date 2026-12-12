package github

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// recentOpenPullRequests selects the open pull requests that every query of a repository lists. The
// most recently updated come first, so that a repository with more than the limit still lists the
// ones people are working on.
const recentOpenPullRequests = `pullRequests(states: OPEN, first: 100, orderBy: {field: UPDATED_AT, direction: DESC})`

// openPullRequestCountMargin leaves room for pull requests opened since the last board load, and
// the bounds keep a page from being pointless to ask for or larger than GitHub allows.
const (
	openPullRequestCountMargin = 5
	smallestTimelinePage       = 10
	largestTimelinePage        = 100
)

// timelinePageSize is how many pull requests of a repository the timeline asks for. GitHub charges
// for the items a page could hold, so a page sized to the repository's open pull requests costs far
// less than the largest page. Before the board has loaded, the count is unknown and the largest
// page is used.
func (github *provider) timelinePageSize(source pullrequests.Repository) int {
	github.mutex.Lock()
	defer github.mutex.Unlock()
	count, known := github.openPullRequestCounts[source]
	if !known {
		return largestTimelinePage
	}
	return min(max(count+openPullRequestCountMargin, smallestTimelinePage), largestTimelinePage)
}

func (github *provider) rememberOpenPullRequestCount(source pullrequests.Repository, count int) {
	github.mutex.Lock()
	defer github.mutex.Unlock()
	if github.openPullRequestCounts == nil {
		github.openPullRequestCounts = map[pullrequests.Repository]int{}
	}
	github.openPullRequestCounts[source] = count
}

const pullRequestFields = `
fragment pullRequestFields on Repository {
  ` + recentOpenPullRequests + ` {
    nodes { ...pullRequestNodeFields }
  }
}
`

const pullRequestNodeFields = `
fragment pullRequestNodeFields on PullRequest {
  number
  title
  url
  isDraft
  headRefOid
  headRefName
  baseRefName
  isCrossRepository
  mergeable
  autoMergeRequest { enabledAt }
  isInMergeQueue
  updatedAt
  reviewDecision
  author { login __typename }
  reviewRequests(first: 20) {
    nodes {
      requestedReviewer {
        __typename
        ... on User { login }
        ... on Team { slug }
      }
    }
  }
}
`

const pullRequestQuery = `
query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) { state ...pullRequestNodeFields }
  }
}
` + pullRequestNodeFields

const lineCountsQuery = `
query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    ` + recentOpenPullRequests + ` { nodes { url additions deletions } }
  }
}
`

const ciStatesQuery = `
query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    ` + recentOpenPullRequests + ` {
      nodes { url commits(last: 1) { nodes { commit { statusCheckRollup { state } } } } }
    }
  }
}
`

type pullRequestNode struct {
	Number            int
	Title             string
	URL               string `json:"url"`
	IsDraft           bool
	HeadRefOid        string
	HeadRefName       string
	BaseRefName       string
	IsCrossRepository bool
	Mergeable         string
	AutoMergeRequest  *struct{ EnabledAt string }
	IsInMergeQueue    bool
	UpdatedAt         time.Time
	ReviewDecision    string
	Author            *authorNode
	ReviewRequests    struct {
		Nodes []struct {
			RequestedReviewer *struct {
				Typename string `json:"__typename"`
				Login    string
				Slug     string
			}
		}
	}
}

type authorNode struct {
	Login    string
	Typename string `json:"__typename"`
}

// login is the author's login, or the one GitHub shows for an account that no longer exists.
func (author *authorNode) login() string {
	if author == nil {
		return "ghost"
	}
	return author.Login
}

func (author *authorNode) isBot() bool {
	return author != nil && author.Typename == "Bot"
}

func reviewDecisionFrom(text string) pullrequests.ReviewDecision {
	switch text {
	case "APPROVED":
		return pullrequests.ReviewDecisionApproved
	case "CHANGES_REQUESTED":
		return pullrequests.ReviewDecisionChangesRequested
	}
	return pullrequests.ReviewDecisionNone
}

func ciStateFrom(text string) pullrequests.CIState {
	switch text {
	case "SUCCESS":
		return pullrequests.CIStatePassing
	case "FAILURE", "ERROR":
		return pullrequests.CIStateFailing
	case "PENDING", "EXPECTED":
		return pullrequests.CIStateRunning
	}
	return pullrequests.CIStateNone
}

func (node pullRequestNode) pullRequest(source pullrequests.Repository) pullrequests.PullRequest {
	result := pullrequests.PullRequest{
		Repository:              source,
		Number:                  node.Number,
		Title:                   node.Title,
		URL:                     node.URL,
		Author:                  node.Author.login(),
		IsBot:                   node.Author.isBot(),
		IsDraft:                 node.IsDraft,
		HeadCommit:              node.HeadRefOid,
		HeadBranch:              node.HeadRefName,
		BaseBranch:              node.BaseRefName,
		HeadInAnotherRepository: node.IsCrossRepository,
		// GitHub reports UNKNOWN while it is still working the answer out, which is not a conflict.
		HasConflicts:   node.Mergeable == "CONFLICTING",
		AutoMerge:      node.AutoMergeRequest != nil,
		InMergeQueue:   node.IsInMergeQueue,
		ReviewDecision: reviewDecisionFrom(node.ReviewDecision),
		UpdatedAt:      node.UpdatedAt,
	}
	for _, request := range node.ReviewRequests.Nodes {
		reviewer := request.RequestedReviewer
		if reviewer == nil {
			continue
		}
		if reviewer.Typename == "Team" {
			result.RequestedTeams = append(result.RequestedTeams, reviewer.Slug)
		} else if reviewer.Login != "" {
			result.RequestedUsers = append(result.RequestedUsers, reviewer.Login)
		}
	}
	return result
}

// PullRequests asks for every repository in one query. The owner is written into each
// alias, because the repositories may belong to different owners.
func (github *provider) PullRequests() (pullRequests []pullrequests.PullRequest, viewer string, err error) {
	var selections strings.Builder
	for index, source := range github.repositories {
		fmt.Fprintf(&selections, "repository%d: repository(owner: %q, name: %q) { ...pullRequestFields }\n", index, source.Owner, source.Name)
	}
	query := "query { viewer { login }\n" + selections.String() + "}\n" + pullRequestFields + pullRequestNodeFields

	output, err := shell.Run("gh", "api", "graphql", "-f", "query="+query)
	if err != nil {
		return nil, "", err
	}
	var response struct {
		Data map[string]json.RawMessage
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, "", err
	}
	var viewerNode struct{ Login string }
	if err := json.Unmarshal(response.Data["viewer"], &viewerNode); err != nil {
		return nil, "", err
	}
	for index, source := range github.repositories {
		var repositoryNode struct {
			PullRequests struct{ Nodes []pullRequestNode }
		}
		if err := json.Unmarshal(response.Data[fmt.Sprintf("repository%d", index)], &repositoryNode); err != nil {
			return nil, "", err
		}
		github.rememberOpenPullRequestCount(source, len(repositoryNode.PullRequests.Nodes))
		for _, node := range repositoryNode.PullRequests.Nodes {
			pullRequests = append(pullRequests, node.pullRequest(source))
		}
	}
	sort.SliceStable(pullRequests, func(i, j int) bool {
		return pullRequests[i].UpdatedAt.After(pullRequests[j].UpdatedAt)
	})
	return pullRequests, viewerNode.Login, nil
}

// PullRequest asks for one pull request again, to refresh a row without loading every
// repository. A pull request that was merged or closed is no longer open.
func (github *provider) PullRequest(pr pullrequests.PullRequest) (pullrequests.PullRequest, bool, error) {
	output, err := shell.Run(
		"gh", "api", "graphql", "-f", "query="+pullRequestQuery,
		"-f", "owner="+pr.Repository.Owner, "-f", "name="+pr.Repository.Name, "-F", fmt.Sprintf("number=%d", pr.Number),
	)
	if err != nil {
		return pullrequests.PullRequest{}, false, err
	}
	var response struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					State string
					pullRequestNode
				}
			}
		}
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return pullrequests.PullRequest{}, false, err
	}
	found := response.Data.Repository.PullRequest
	current := found.pullRequest(pr.Repository)
	current.Merged = found.State == "MERGED"
	return current, found.State == "OPEN", nil
}

// LineCounts and CIStates are separate from PullRequests because GitHub computes both
// slowly, and the board should not wait for them.
func (github *provider) LineCounts(source pullrequests.Repository) (map[string]pullrequests.LineCount, error) {
	output, err := shell.Run(
		"gh", "api", "graphql", "-f", "query="+lineCountsQuery, "-f", "owner="+source.Owner, "-f", "name="+source.Name,
	)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data struct {
			Repository struct {
				PullRequests struct {
					Nodes []struct {
						URL       string `json:"url"`
						Additions int
						Deletions int
					}
				}
			}
		}
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, err
	}
	counts := map[string]pullrequests.LineCount{}
	for _, node := range response.Data.Repository.PullRequests.Nodes {
		counts[node.URL] = pullrequests.LineCount{Additions: node.Additions, Deletions: node.Deletions}
	}
	return counts, nil
}

// CIStates maps each open pull request's URL to its CI state, with none for no checks.
func (github *provider) CIStates(source pullrequests.Repository) (map[string]pullrequests.CIState, error) {
	output, err := shell.Run(
		"gh", "api", "graphql", "-f", "query="+ciStatesQuery, "-f", "owner="+source.Owner, "-f", "name="+source.Name,
	)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data struct {
			Repository struct {
				PullRequests struct {
					Nodes []struct {
						URL     string `json:"url"`
						Commits struct {
							Nodes []struct {
								Commit struct {
									StatusCheckRollup *struct{ State string }
								}
							}
						}
					}
				}
			}
		}
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, err
	}
	states := map[string]pullrequests.CIState{}
	for _, node := range response.Data.Repository.PullRequests.Nodes {
		states[node.URL] = pullrequests.CIStateNone
		if len(node.Commits.Nodes) > 0 && node.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
			states[node.URL] = ciStateFrom(node.Commits.Nodes[0].Commit.StatusCheckRollup.State)
		}
	}
	return states, nil
}
