package pullrequests

import (
	"flag"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// commentRecipient stands in for a plugin that takes written comments, such as one that sends
// them to an agent.
type commentRecipient struct {
	label   string
	applies bool
	// received is the comments the action was run with.
	received []Comment
	// effect is what the action returns, which is nothing unless a test sets it.
	effect plugin.Effect
	// effectFor, when set, decides what the action returns for each comment instead of effect.
	effectFor func(comment Comment) plugin.Effect
}

func newCommentRecipient() *commentRecipient {
	return &commentRecipient{label: "send to a recipient", applies: true}
}

func (*commentRecipient) Name() string { return "recipient" }

func (*commentRecipient) Flags(*flag.FlagSet) {}

func (recipient *commentRecipient) Setup(host *plugin.Host) error {
	host.AddAction(BoardName, plugin.Action{
		Takes:   CommentKind,
		Label:   recipient.label,
		Applies: func(plugin.Selection) bool { return recipient.applies },
		Run: func(selection plugin.Selection) plugin.Effect {
			comment := selection.Value.(Comment)
			recipient.received = append(recipient.received, comment)
			if recipient.effectFor != nil {
				return recipient.effectFor(comment)
			}
			return recipient.effect
		},
	})
	return nil
}

func modelWithRecipient(t *testing.T, provider *fakeProvider, recipient *commentRecipient) *plugin.Model {
	t.Helper()
	return newSetup(provider).alongside(recipient).started(t)
}

const (
	commentQuestion = "Where should this comment go?"
	postOptionLine  = "p " + postCommentOption
	reviewOptionRow = chooseAddToReview + " " + addToReviewOption
)

// chooseAddToReview is the key of the review option of the question a new comment asks.
const chooseAddToReview = "r"

func TestNewCommentAsksWhereItGoesWithPostingAndTheReviewAsOptions(t *testing.T) {
	provider := newFakeProvider()
	editorWrites(t, "Looks good")
	model := loadedBoardWith(t, provider)

	press(t, model, append(pressToTheAddedLine(), "c")...)

	assertShows(t, model, commentQuestion, postOptionLine, reviewOptionRow)
	assertCalls(t, provider)
}

func TestNewCommentAlsoOffersTheActionsOfOtherPluginsAfterTheTwoOptions(t *testing.T) {
	recipient := newCommentRecipient()
	editorWrites(t, "Looks good")
	model := modelWithRecipient(t, newFakeProvider(), recipient)

	press(t, model, append(pressToTheAddedLine(), "c")...)

	assertShows(t, model, postOptionLine, reviewOptionRow, "1 "+recipient.label)
}

func TestNewCommentDoesNotOfferAnActionThatDoesNotApply(t *testing.T) {
	recipient := newCommentRecipient()
	recipient.applies = false
	editorWrites(t, "Looks good")
	model := modelWithRecipient(t, newFakeProvider(), recipient)

	press(t, model, append(pressToTheAddedLine(), "c")...)

	assertShows(t, model, postOptionLine, reviewOptionRow)
	assertDoesNotShow(t, model, recipient.label)
}

func TestChoosingToPostPostsTheNewCommentOnItsLine(t *testing.T) {
	provider := newFakeProvider()
	editorWrites(t, "Looks good")
	model := loadedBoardWith(t, provider)

	press(t, model, append(pressToTheAddedLine(), "c", "p")...)

	assertCalls(t, provider, postCommentCall(provider.pullRequest(1), addedLineTarget, "Looks good"))
	assertShows(t, model, "Comment posted on first.py line 2 (new)")
	assertDoesNotShow(t, model, "pending")
}

func TestPostingALineCommentNamesTheCommitTheDiffWasTakenFrom(t *testing.T) {
	provider := newFakeProvider()
	provider.diffCommit = "commit-of-the-diff"
	editorWrites(t, "Looks good")
	model := loadedBoardWith(t, provider)

	press(t, model, append(pressToTheAddedLine(), "c", "p")...)

	diffed := provider.pullRequest(1)
	diffed.HeadCommit = provider.diffCommit
	assertCalls(t, provider, postCommentCall(diffed, addedLineTarget, "Looks good"))
}

// aNewerDiffArrives delivers a refreshed diff of the first pull request, taken from another commit.
func aNewerDiffArrives(t *testing.T, model *plugin.Model, provider *fakeProvider, commit string) {
	t.Helper()
	plugintest.Send(t, model, diffLoadedMessage{
		pullRequest: provider.pullRequest(1), load: laterThanAnyDiffLoad,
		diff: loadedDiff{files: parseDiff(provider.diff), headCommit: commit},
	})
}

func TestPostingALineCommentNamesTheCommitItWasWrittenAgainstWhenANewerDiffArrivesFirst(t *testing.T) {
	provider := newFakeProvider()
	provider.diffCommit = "commit-written-against"
	editorWrites(t, "Looks good")
	model := loadedBoardWith(t, provider)
	press(t, model, "enter", "esc")
	press(t, model, append(pressToTheAddedLine(), "c")...)

	aNewerDiffArrives(t, model, provider, "commit-of-the-newer-diff")
	press(t, model, "p")

	written := provider.pullRequest(1)
	written.HeadCommit = "commit-written-against"
	assertCalls(t, provider, postCommentCall(written, addedLineTarget, "Looks good"))
}

func TestPostingAKeptCommentAgainNamesTheCommitItWasWrittenAgainst(t *testing.T) {
	provider := newFakeProvider()
	provider.diffCommit = "commit-written-against"
	editorWrites(t, "Looks good", "")
	model := loadedBoardWith(t, provider)
	press(t, model, append(pressToTheAddedLine(), "c", "esc")...)
	aNewerDiffArrives(t, model, provider, "commit-of-the-newer-diff")

	press(t, model, "c", "p")

	written := provider.pullRequest(1)
	written.HeadCommit = "commit-written-against"
	assertCalls(t, provider, postCommentCall(written, addedLineTarget, "Looks good"))
}

func TestFailedCommentIsReportedOnceWhileItsScreenIsOpen(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("PostComment", errorForTests)
	editorWrites(t, "Looks good")
	model := loadedBoardWith(t, provider)

	press(t, model, append(pressToTheAddedLine(), "c", "p")...)

	shown := view(model)
	if count := strings.Count(shown, "Failed:"); count != 1 {
		t.Fatalf("the failure is shown %d times:\n%s", count, shown)
	}
	assertShows(t, model, "the comment began: Looks good")
}

// postingAfterTheScreenClosed chooses to post, closes the diff screen before the post has run, and
// then lets the post finish.
func postingAfterTheScreenClosed(t *testing.T, model *plugin.Model) {
	t.Helper()
	press(t, model, append(pressToTheAddedLine(), "c")...)
	_, posting := model.Update(keyMessage("p"))
	press(t, model, "esc")
	plugintest.Settle(t, model, posting)
}

func TestFailedCommentIsReportedOnTheBoardWithItsFirstLineAfterTheScreenClosed(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("PostComment", errorForTests)
	editorWrites(t, "First line of the remark\nand a second line")
	model := loadedBoardWith(t, provider)

	postingAfterTheScreenClosed(t, model)

	assertShows(t, model, "Failed: "+errorForTests.Error(), "First line of the remark")
	assertDoesNotShow(t, model, "and a second line")
}

func TestPostedCommentReloadsItsRowAfterTheScreenClosed(t *testing.T) {
	provider := newFakeProvider()
	editorWrites(t, "Looks good")
	model := loadedBoardWith(t, provider)
	_, reloadedBefore := provider.loads()

	postingAfterTheScreenClosed(t, model)

	_, reloaded := provider.loads()
	if expected := []string{provider.pullRequest(1).URL}; !slices.Equal(reloaded[len(reloadedBefore):], expected) {
		t.Fatalf("reloaded %v, expected %v", reloaded[len(reloadedBefore):], expected)
	}
	assertShows(t, model, "Comment posted on "+addedLineTarget.label())
}

func TestPostingACommentReloadsItsPullRequestSoTheBoardCanReportIt(t *testing.T) {
	provider := newFakeProvider()
	editorWrites(t, "Looks good")
	model := loadedBoardWith(t, provider)
	_, reloadedBefore := provider.loads()

	press(t, model, append(pressToTheAddedLine(), "c", "p")...)

	_, reloaded := provider.loads()
	if expected := []string{provider.pullRequest(1).URL}; !slices.Equal(reloaded[len(reloadedBefore):], expected) {
		t.Fatalf("reloaded %v, expected %v", reloaded[len(reloadedBefore):], expected)
	}
}

func TestChoosingToAddToTheReviewKeepsTheNewCommentPendingWithoutPosting(t *testing.T) {
	provider := newFakeProvider()
	editorWrites(t, "Looks good")
	model := loadedBoardWith(t, provider)

	press(t, model, append(pressToTheAddedLine(), "c", chooseAddToReview)...)

	assertCalls(t, provider)
	assertShows(t, model, "Added to your review (1 pending) · a submits it", "│ Looks good")
}

func TestChoosingAnotherPluginsActionRunsItWithTheComment(t *testing.T) {
	provider := newFakeProvider()
	recipient := newCommentRecipient()
	editorWrites(t, "Looks good")
	model := modelWithRecipient(t, provider, recipient)

	press(t, model, append(pressToTheAddedLine(), "c", "1")...)

	expected := Comment{PullRequest: provider.pullRequest(1), Target: addedLineTarget, Body: "Looks good"}
	if len(recipient.received) != 1 || !reflect.DeepEqual(recipient.received[0], expected) {
		t.Fatalf("the action received %v, expected %v", recipient.received, expected)
	}
	assertCalls(t, provider)
	assertDoesNotShow(t, model, "pending")
}

func TestAnotherPluginsSuccessfulSendDropsTheCommentAndSaysSo(t *testing.T) {
	recipient := newCommentRecipient()
	recipient.effect = plugin.Effect{Command: func() error { return nil }}
	session := editorWrites(t, "Looks good", "")
	model := modelWithRecipient(t, newFakeProvider(), recipient)

	press(t, model, append(pressToTheAddedLine(), "c", "1")...)
	notice := view(model)
	press(t, model, "c")

	if len(session.opened) != 2 || session.opened[1] != "" {
		t.Fatalf("the editor was opened with %q", session.opened)
	}
	if expected := "Sent with " + recipient.label + "."; !strings.Contains(notice, expected) {
		t.Fatalf("view after sending:\n%s", notice)
	}
}

func TestAnotherPluginsFailedSendKeepsTheCommentAndOffersAnotherTry(t *testing.T) {
	recipient := newCommentRecipient()
	recipient.effect = plugin.Effect{Command: func() error { return errorForTests }}
	session := editorWrites(t, "Looks good", "")
	model := modelWithRecipient(t, newFakeProvider(), recipient)

	press(t, model, append(pressToTheAddedLine(), "c", "1")...)
	notice := view(model)
	press(t, model, "c")

	if len(session.opened) != 2 || session.opened[1] != "Looks good" {
		t.Fatalf("the editor was opened with %q", session.opened)
	}
	if !strings.Contains(notice, "Failed: "+errorForTests.Error()+" · press c to try again") {
		t.Fatalf("view after failing:\n%s", notice)
	}
}

func TestCancellingAChoiceTheOtherPluginsActionAsksKeepsTheComment(t *testing.T) {
	recipient := newCommentRecipient()
	recipient.effect = plugin.Effect{Choice: &plugin.Choice{Question: "Which one?", Options: []plugin.ChoiceOption{{Label: "first"}, {Label: "second"}}}}
	session := editorWrites(t, "Looks good", "")
	model := modelWithRecipient(t, newFakeProvider(), recipient)

	press(t, model, append(pressToTheAddedLine(), "c", "1", "esc", "c")...)

	if len(session.opened) != 2 || session.opened[1] != "Looks good" {
		t.Fatalf("the editor was opened with %q", session.opened)
	}
}

func TestHandingTheCommentToAnotherPluginsActionIsShownWhileItAsks(t *testing.T) {
	recipient := newCommentRecipient()
	recipient.effect = plugin.Effect{Choice: &plugin.Choice{Question: "Which one?", Options: []plugin.ChoiceOption{{Label: "first"}, {Label: "second"}}}}
	editorWrites(t, "Looks good")
	model := modelWithRecipient(t, newFakeProvider(), recipient)

	press(t, model, append(pressToTheAddedLine(), "c", "1", "esc")...)

	assertShows(t, model, "Handing to "+recipient.label+"…")
}

func TestCancellingTheChoiceKeepsTheTextForTheNextCommentOnTheLine(t *testing.T) {
	provider := newFakeProvider()
	session := editorWrites(t, "Looks good", "")
	model := loadedBoardWith(t, provider)

	press(t, model, append(pressToTheAddedLine(), "c", "esc")...)
	notice := view(model)
	press(t, model, "c")

	assertCalls(t, provider)
	if len(session.opened) != 2 || session.opened[1] != "Looks good" {
		t.Fatalf("the editor was opened with %q", session.opened)
	}
	if !strings.Contains(notice, commentKeptMessage) {
		t.Fatalf("view after cancelling:\n%s", notice)
	}
	assertDoesNotShow(t, model, "pending")
}

func TestEditingAPendingCommentAsksNothing(t *testing.T) {
	editorWrites(t, "First draft", "Second draft")
	model := loadedBoard(t)

	press(t, model, append(pressToTheAddedLine(), "c", chooseAddToReview, "c")...)

	assertShows(t, model, "Pending comment updated.", "│ Second draft")
	assertDoesNotShow(t, model, commentQuestion)
}

func TestReplyOffersPostingAndAnotherPluginsActionButNotTheReview(t *testing.T) {
	recipient := newCommentRecipient()
	editorWrites(t, "Thanks")
	model := modelWithRecipient(t, newFakeProvider(), recipient)

	press(t, model, append(postedThreadRows, "c")...)

	assertShows(t, model, commentQuestion, postOptionLine, "1 "+recipient.label)
	assertDoesNotShow(t, model, addToReviewOption)
}

func TestChoosingToPostAReplyPostsItInTheThread(t *testing.T) {
	provider := newFakeProvider()
	editorWrites(t, "Thanks")
	model := modelWithRecipient(t, provider, newCommentRecipient())

	press(t, model, append(postedThreadRows, "c", "p")...)

	root := provider.comments[0]
	target := CommentTarget{Path: root.Path, Line: root.Line, Side: root.Side, ReplyTo: root.ID, ReplyAuthor: root.Author}
	assertCalls(t, provider, postCommentCall(provider.pullRequest(1), target, "Thanks"))
}

func TestChoosingAnotherPluginsActionForAReplyPassesTheThreadTarget(t *testing.T) {
	provider := newFakeProvider()
	recipient := newCommentRecipient()
	editorWrites(t, "Thanks")
	model := modelWithRecipient(t, provider, recipient)

	press(t, model, append(postedThreadRows, "c", "1")...)

	root := provider.comments[0]
	expectedTarget := CommentTarget{Path: root.Path, Line: root.Line, Side: root.Side, ReplyTo: root.ID, ReplyAuthor: root.Author}
	if len(recipient.received) != 1 || recipient.received[0].Target != expectedTarget || recipient.received[0].Body != "Thanks" {
		t.Fatalf("the action received %v", recipient.received)
	}
	assertCalls(t, provider)
}

func TestCancellingTheChoiceOfAReplyKeepsItsTextForTheNextReply(t *testing.T) {
	session := editorWrites(t, "Thanks", "")
	model := modelWithRecipient(t, newFakeProvider(), newCommentRecipient())

	press(t, model, append(postedThreadRows, "c", "esc", "c")...)

	if len(session.opened) != 2 || session.opened[1] != "Thanks" {
		t.Fatalf("the editor was opened with %q", session.opened)
	}
}

func TestFailedNewCommentIsOfferedAgainOnTheNextComment(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("PostComment", errorForTests)
	session := editorWrites(t, "Looks good", "")
	model := loadedBoardWith(t, provider)

	press(t, model, append(pressToTheAddedLine(), "c", "p")...)
	press(t, model, "c")

	if len(session.opened) != 2 || session.opened[1] != "Looks good" {
		t.Fatalf("the editor was opened with %q", session.opened)
	}
}

// gatedSend is a send that does not finish until it is released, and then fails with err.
type gatedSend struct {
	started chan struct{}
	release chan struct{}
	err     error
}

func newGatedSend(err error) *gatedSend {
	return &gatedSend{started: make(chan struct{}), release: make(chan struct{}), err: err}
}

func (send *gatedSend) command() error {
	close(send.started)
	<-send.release
	return send.err
}

func TestAFailedSendKeepsItsCommentWhenAnEarlierSendOfAnotherCommentFinishesFirst(t *testing.T) {
	const firstBody, secondBody = "First comment", "Second comment"
	firstSend, secondSend := newGatedSend(nil), newGatedSend(errorForTests)
	recipient := newCommentRecipient()
	recipient.effectFor = func(comment Comment) plugin.Effect {
		if comment.Body == firstBody {
			return plugin.Effect{Command: firstSend.command}
		}
		return plugin.Effect{Command: secondSend.command}
	}
	session := editorWrites(t, firstBody, secondBody, "")
	model := modelWithRecipient(t, newFakeProvider(), recipient)
	// Each send blocks inside its own goroutine, as a slow send does in the program, while the
	// next comment is written. The channels hand the model from one goroutine to the next.
	firstReturned, secondReturned := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(firstReturned)
		press(t, model, append(pressToTheAddedLine(), "c", "1")...)
	}()
	<-firstSend.started
	go func() {
		defer close(secondReturned)
		press(t, model, "up", "c", "1")
	}()
	<-secondSend.started

	close(firstSend.release)
	<-firstReturned
	close(secondSend.release)
	<-secondReturned

	assertShows(t, model, "Failed: "+errorForTests.Error()+" · press c to try again")
	press(t, model, "c")
	if len(session.opened) != 3 || session.opened[2] != secondBody {
		t.Fatalf("the editor was opened with %q, expected the second comment's text last", session.opened)
	}
}
