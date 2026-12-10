package pullrequests

import (
	"fmt"
	"strings"
	"testing"
)

var messagedPullRequest = PullRequest{
	Repository: Repository{Owner: "acme", Name: "storefront"},
	Number:     1,
	Title:      "Add the sign-in form",
	URL:        "https://example.test/pull/1",
	HeadBranch: "sign-in",
}

// prefillWithoutBlankLine is what a message about the pull request starts with, without the
// empty line to write on.
func prefillWithoutBlankLine() string {
	pullRequest := messagedPullRequest
	return fmt.Sprintf("About pull request %s/%s#%d: %s\nURL: %s\nBranch: %s",
		pullRequest.Repository.Owner, pullRequest.Repository.Name, pullRequest.Number, pullRequest.Title, pullRequest.URL, pullRequest.HeadBranch)
}

func commentOn(pullRequest PullRequest, body string) Comment {
	return Comment{
		PullRequest: pullRequest,
		Target:      CommentTarget{Path: "src/sign_in.py", Line: 42, Side: CommentSideNew},
		Body:        body,
	}
}

func replyTo(pullRequest PullRequest, author, body string) Comment {
	comment := commentOn(pullRequest, body)
	comment.Target.ReplyTo = 7
	comment.Target.ReplyAuthor = author
	return comment
}

func TestCommentMessageNamesThePullRequestTheLineAndHasTheCommentLast(t *testing.T) {
	comment := commentOn(messagedPullRequest, "Please rename this.")
	target := comment.Target

	text := comment.Message()

	expected := prefillWithoutBlankLine() + fmt.Sprintf("\nFile: %s, line %d (new side)\n\n%s", target.Path, target.Line, comment.Body)
	if text != expected {
		t.Fatalf("message = %q, expected %q", text, expected)
	}
}

func TestCommentMessageForAWholeFileCommentNamesTheFileAndNoLine(t *testing.T) {
	comment := commentOn(messagedPullRequest, "This file should be split up.")
	comment.Target = CommentTarget{Path: comment.Target.Path, WholeFile: true}

	text := comment.Message()

	expected := prefillWithoutBlankLine() + fmt.Sprintf("\nFile: %s (whole file)\n\n%s", comment.Target.Path, comment.Body)
	if text != expected {
		t.Fatalf("message = %q, expected %q", text, expected)
	}
	if strings.Contains(text, "line") && strings.Contains(text, "side)") {
		t.Fatalf("a whole-file message should not name a line: %q", text)
	}
}

func TestCommentMessageOnTheOldSideSaysSo(t *testing.T) {
	comment := commentOn(messagedPullRequest, "Why remove this?")
	comment.Target.Side = CommentSideOld

	text := comment.Message()

	if !strings.Contains(text, fmt.Sprintf("File: %s, line %d (old side)", comment.Target.Path, comment.Target.Line)) {
		t.Fatalf("message = %q", text)
	}
}

func TestCommentMessageForAReplyNamesWhoseCommentItAnswers(t *testing.T) {
	comment := replyTo(messagedPullRequest, "reviewer", "Done.")
	target := comment.Target

	text := comment.Message()

	expected := prefillWithoutBlankLine() + fmt.Sprintf("\nFile: %s, line %d (new side)\nIn reply to %s's comment\n\n%s", target.Path, target.Line, target.ReplyAuthor, comment.Body)
	if text != expected {
		t.Fatalf("message = %q, expected %q", text, expected)
	}
}

func TestCommentMessageForAConversationCommentReplacesTheFileLine(t *testing.T) {
	comment := commentOn(messagedPullRequest, "Thanks.")
	comment.Target = CommentTarget{Conversation: true}

	text := comment.Message()

	expected := prefillWithoutBlankLine() + "\nComment on the conversation\n\n" + comment.Body
	if text != expected || strings.Contains(text, "File:") {
		t.Fatalf("message = %q, expected %q", text, expected)
	}
}

func TestCommentMessageForAConversationReplyNamesTheAuthorItAnswers(t *testing.T) {
	comment := commentOn(messagedPullRequest, "Thanks.")
	comment.Target = CommentTarget{Conversation: true, ReplyAuthor: "reviewer"}

	text := comment.Message()

	expected := prefillWithoutBlankLine() + "\nComment on the conversation, in reply to " + comment.Target.ReplyAuthor + "\n\n" + comment.Body
	if text != expected {
		t.Fatalf("message = %q, expected %q", text, expected)
	}
}

func TestCommentMessageForANewCommentSaysNothingAboutAReply(t *testing.T) {

	text := commentOn(messagedPullRequest, "Fine.").Message()

	if strings.Contains(text, "In reply to") {
		t.Fatalf("message = %q", text)
	}
}
