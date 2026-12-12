package github

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// timelineQuery asks for the last few things that happened on each open pull request. A pull
// request's other timeline items, such as commits and labels, are left out by the item types.
// Reviews are asked for apart from the timeline items because GitHub leaves the review that holds a
// reply on a diff thread out of the timeline.
const timelineQuery = `
query($owner: String!, $name: String!, $pageSize: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequests(states: OPEN, first: $pageSize, orderBy: {field: UPDATED_AT, direction: DESC}) {
      nodes {
        number
        url
        timelineItems(last: 10, itemTypes: [ISSUE_COMMENT, READY_FOR_REVIEW_EVENT, CONVERT_TO_DRAFT_EVENT, REVIEW_REQUESTED_EVENT, AUTO_MERGE_ENABLED_EVENT, AUTO_MERGE_DISABLED_EVENT]) {
          nodes {
            __typename
            ... on IssueComment { id author { login __typename } createdAt }
            ... on ReadyForReviewEvent { id actor { login __typename } createdAt }
            ... on ConvertToDraftEvent { id actor { login __typename } createdAt }
            ... on ReviewRequestedEvent { id actor { login __typename } createdAt requestedReviewer { ... on User { login } ... on Team { slug } } }
            ... on AutoMergeEnabledEvent { id actor { login __typename } createdAt }
            ... on AutoMergeDisabledEvent { id actor { login __typename } createdAt }
          }
        }
        reviews(last: 10) { nodes { id author { login __typename } state body submittedAt comments(first: 1) { nodes { replyTo { id } } } } }
      }
    }
  }
}
`

// timelineNode is one timeline item of any of the requested types. A comment has an author, and the
// events have an actor.
type timelineNode struct {
	Typename          string `json:"__typename"`
	ID                string
	Author            *authorNode
	Actor             *authorNode
	CreatedAt         time.Time
	RequestedReviewer *struct {
		Login string
		Slug  string
	}
}

// item is the neutral item for the node, and false for a type that is not part of the timeline.
func (node timelineNode) item() (pullrequests.TimelineItem, bool) {
	item := pullrequests.TimelineItem{ID: node.ID, Time: node.CreatedAt}
	who := node.Actor
	switch node.Typename {
	case "IssueComment":
		item.Kind, who = pullrequests.TimelineComment, node.Author
	case "ReadyForReviewEvent":
		item.Kind = pullrequests.TimelineReadyForReview
	case "ConvertToDraftEvent":
		item.Kind = pullrequests.TimelineConvertedToDraft
	case "ReviewRequestedEvent":
		item.Kind = pullrequests.TimelineReviewRequested
		if reviewer := node.RequestedReviewer; reviewer != nil {
			item.Subject = reviewer.Login
			if item.Subject == "" {
				item.Subject = reviewer.Slug
			}
		}
	case "AutoMergeEnabledEvent":
		item.Kind = pullrequests.TimelineAutoMergeEnabled
	case "AutoMergeDisabledEvent":
		item.Kind = pullrequests.TimelineAutoMergeDisabled
	default:
		return pullrequests.TimelineItem{}, false
	}
	item.Actor, item.ActorIsBot = who.login(), who.isBot()
	return item, true
}

// reviewNode is one submitted or pending review of a pull request.
type reviewNode struct {
	ID          string
	Author      *authorNode
	State       string
	Body        string
	SubmittedAt time.Time
	Comments    struct {
		Nodes []struct{ ReplyTo *struct{ ID string } }
	}
}

// item is the neutral item for the review, and false for a review that has not been submitted: a
// pending or dismissed review is not part of the timeline.
func (node reviewNode) item() (pullrequests.TimelineItem, bool) {
	state, submitted := reviewStateFrom(node.State)
	if !submitted {
		return pullrequests.TimelineItem{}, false
	}
	// A review is created when the reviewer starts writing it, so it is timed by its submission.
	item := pullrequests.TimelineItem{
		ID: node.ID, Kind: pullrequests.TimelineReview, Review: state, Time: node.SubmittedAt,
		Actor: node.Author.login(), ActorIsBot: node.Author.isBot(),
	}
	// GitHub wraps every comment on a diff line in a review of its own that has no text, so a
	// review like that is the comment, not a review. A reply in a thread is wrapped the same way.
	if state == pullrequests.ReviewStateCommented && node.Body == "" {
		item.Kind, item.Review = pullrequests.TimelineDiffComment, pullrequests.ReviewStateNone
		if len(node.Comments.Nodes) > 0 && node.Comments.Nodes[0].ReplyTo != nil {
			item.Kind = pullrequests.TimelineDiffReply
		}
	}
	return item, true
}

// Timeline lists the last few comments, reviews, and changes of state of each open pull request,
// which the board polls to report what happened and who did it.
func (github *provider) Timeline(source pullrequests.Repository) ([]pullrequests.TimelineItem, error) {
	output, err := shell.Run(
		"gh", "api", "graphql", "-f", "query="+timelineQuery, "-f", "owner="+source.Owner, "-f", "name="+source.Name,
		"-F", fmt.Sprintf("pageSize=%d", github.timelinePageSize(source)),
	)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data struct {
			Repository struct {
				PullRequests struct {
					Nodes []struct {
						Number        int
						URL           string `json:"url"`
						TimelineItems struct{ Nodes []timelineNode }
						Reviews       struct{ Nodes []reviewNode }
					}
				}
			}
		}
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, err
	}
	var items []pullrequests.TimelineItem
	for _, pullRequest := range response.Data.Repository.PullRequests.Nodes {
		var pullRequestItems []pullrequests.TimelineItem
		for _, node := range pullRequest.TimelineItems.Nodes {
			if item, listed := node.item(); listed {
				pullRequestItems = append(pullRequestItems, item)
			}
		}
		for _, node := range pullRequest.Reviews.Nodes {
			if item, listed := node.item(); listed {
				pullRequestItems = append(pullRequestItems, item)
			}
		}
		// Each list is in time order but the two together are not.
		sort.SliceStable(pullRequestItems, func(left, right int) bool {
			return pullRequestItems[left].Time.Before(pullRequestItems[right].Time)
		})
		for _, item := range pullRequestItems {
			item.PullRequest, item.Repository, item.Number = pullRequest.URL, source, pullRequest.Number
			items = append(items, item)
		}
	}
	return items, nil
}
