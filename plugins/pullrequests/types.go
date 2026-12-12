package pullrequests

import (
	"fmt"
	"strings"
	"time"
)

type Repository struct {
	Owner string
	Name  string
}

func (repository Repository) FullName() string {
	return repository.Owner + "/" + repository.Name
}

// CIState is the combined result of a pull request's checks.
type CIState int

const (
	CIStateNone CIState = iota
	CIStatePassing
	CIStateFailing
	CIStateRunning
)

type ReviewDecision int

const (
	ReviewDecisionNone ReviewDecision = iota
	ReviewDecisionApproved
	ReviewDecisionChangesRequested
)

type LineCount struct {
	Additions int
	Deletions int
}

// Reviewer is who a review is requested from: a person, or the review team when Team is set. For
// the team, Login is the team's name.
type Reviewer struct {
	Login string
	Team  bool
}

// Description is a pull request's title and the markdown body under it.
type Description struct {
	Title string
	Body  string
}

type PullRequest struct {
	Repository Repository
	Number     int
	Title      string
	URL        string
	Author     string
	IsBot      bool
	IsDraft    bool
	HeadCommit string
	// HeadBranch is the name of the branch the pull request comes from, which other plugins
	// can match their own rows against.
	HeadBranch string
	// BaseBranch is the branch the pull request merges into.
	BaseBranch string
	// HeadInAnotherRepository is true when HeadBranch is a branch of a different repository than
	// the one the pull request is in, so the branch name says nothing about branches here.
	HeadInAnotherRepository bool
	// HasConflicts is true when the pull request cannot merge cleanly into its base branch.
	HasConflicts bool
	AutoMerge    bool
	InMergeQueue bool
	// Merged is true when the pull request was merged. Only a pull request that is no longer open can be.
	Merged         bool
	ReviewDecision ReviewDecision
	UpdatedAt      time.Time
	RequestedUsers []string
	RequestedTeams []string
}

// MessagePrefill is what a message about the pull request starts with: enough to tell the
// receiver exactly which pull request the text is about, and an empty line to write on.
func (pullRequest PullRequest) MessagePrefill() string {
	repository := pullRequest.Repository
	return fmt.Sprintf("About pull request %s/%s#%d: %s\nURL: %s\nBranch: %s\n\n",
		repository.Owner, repository.Name, pullRequest.Number, pullRequest.Title, pullRequest.URL, pullRequest.HeadBranch)
}

// TimelineKind is what happened in a TimelineItem.
type TimelineKind int

const (
	TimelineComment TimelineKind = iota
	// TimelineDiffComment is a comment on the diff, which the provider lists apart from a review that
	// has something to say.
	TimelineDiffComment
	// TimelineDiffReply is a reply to a comment on the diff.
	TimelineDiffReply
	TimelineReview
	TimelineReadyForReview
	TimelineConvertedToDraft
	TimelineReviewRequested
	TimelineAutoMergeEnabled
	TimelineAutoMergeDisabled
)

// TimelineItem is one thing that happened on an open pull request.
type TimelineItem struct {
	// ID is the same for the same item every time the provider lists it.
	ID string
	// PullRequest is the URL of the pull request, which is the key of its row.
	PullRequest string
	Repository  Repository
	Number      int
	Kind        TimelineKind
	// Actor is who did it. ActorIsBot is true for an automated account, whose items are not events.
	Actor      string
	ActorIsBot bool
	// Review is the state of a submitted review, for a TimelineReview.
	Review ReviewState
	// Subject is the person or team a review was requested from, for a TimelineReviewRequested.
	Subject string
	Time    time.Time
}

// Label names the pull request by its repository and number, such as "storefront #12", for notices
// and event summaries.
func (pr PullRequest) Label() string {
	return fmt.Sprintf("%s #%d", pr.Repository.Name, pr.Number)
}

// CommentSide says which version of a file a review comment is about.
type CommentSide int

const (
	CommentSideNew CommentSide = iota
	CommentSideOld
)

// CommentTarget is the diff line a review comment attaches to, or the whole file at Path. The
// side is old for a line that exists only in the old file, and new otherwise. A reply names the
// comment it answers. For a whole-file target, Line and Side are unused. A conversation target is
// a comment on the pull request as a whole, which uses none of Path, Line, Side, WholeFile, or
// ReplyTo; a reply there names only the author it answers, because the conversation has no threads.
type CommentTarget struct {
	Path         string
	Line         int
	Side         CommentSide
	WholeFile    bool
	ReplyTo      int64
	ReplyAuthor  string
	Conversation bool
}

// CommentKind is the kind of value the diff and description screens offer a written comment as.
const CommentKind = "comment"

// Comment is a comment written on the diff or description screen, offered to other plugins' actions.
type Comment struct {
	PullRequest PullRequest
	Target      CommentTarget
	Body        string
}

// Message is the text sent for a comment: the pull request it is on, where in the diff it
// is, and the comment.
func (comment Comment) Message() string {
	return strings.TrimRight(comment.PullRequest.MessagePrefill(), "\n") + "\n" + commentLines(comment.Target) + "\n\n" + comment.Body
}

// commentLines say where the comment is, which is a line of a file or the conversation, and who it answers.
func commentLines(target CommentTarget) string {
	if target.Conversation {
		if target.ReplyAuthor != "" {
			return "Comment on the conversation, in reply to " + target.ReplyAuthor
		}
		return "Comment on the conversation"
	}
	lines := fmt.Sprintf("File: %s (whole file)", target.Path)
	if !target.WholeFile {
		side := "new"
		if target.Side == CommentSideOld {
			side = "old"
		}
		lines = fmt.Sprintf("File: %s, line %d (%s side)", target.Path, target.Line, side)
	}
	if target.ReplyTo != 0 {
		lines += fmt.Sprintf("\nIn reply to %s's comment", target.ReplyAuthor)
	}
	return lines
}

func (target CommentTarget) label() string {
	if target.Conversation {
		return "the conversation"
	}
	if target.WholeFile {
		return target.Path + " (whole file)"
	}
	version := "new"
	if target.Side == CommentSideOld {
		version = "old"
	}
	return fmt.Sprintf("%s line %d (%s)", target.Path, target.Line, version)
}

// ReviewEvent is how a submitted review ends.
type ReviewEvent int

const (
	ReviewEventApprove ReviewEvent = iota
	ReviewEventRequestChanges
	ReviewEventComment
)

// ReviewState is the state a submitted review was left in.
type ReviewState int

const (
	// ReviewStateNone marks a conversation entry that is a plain comment, not a review.
	ReviewStateNone ReviewState = iota
	ReviewStateApproved
	ReviewStateChangesRequested
	ReviewStateCommented
)

// ConversationEntry is a comment on the pull request as a whole, or the text of a submitted review.
type ConversationEntry struct {
	Author  string
	Body    string
	Created time.Time
	// Review is the state of a submitted review, or ReviewStateNone for a plain comment.
	Review ReviewState
}

// DraftComment is a line comment or a whole-file comment waiting in a pending review. A
// whole-file comment has no line, and its side is the new one.
type DraftComment struct {
	Path string
	Line int
	Side CommentSide
	// WholeFile is true for a comment on the file as a whole rather than on a line.
	WholeFile bool
	Body      string
	// Commit is the head commit of the diff the comment was written against, or empty when that
	// is not known.
	Commit string
}

// Review is what a reviewer submits in one go.
type Review struct {
	Event    ReviewEvent
	Body     string
	Comments []DraftComment
	// Commit is the head commit that the comments were written against, or empty when none of
	// them knows one. The review is made on that commit, so that their line numbers hold.
	Commit string
}

// ReviewComment is one comment on a line of a diff, or on a whole file. A line comment whose
// code has since changed has no Line. A whole-file comment has no line or side to use.
type ReviewComment struct {
	ID        int64
	InReplyTo int64
	Path      string
	Line      int
	Side      CommentSide
	WholeFile bool
	Author    string
	Body      string
	CreatedAt time.Time
}
