package pullrequests

import (
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

const wholeFileRemark = "Split this file up."

var wholeFileTarget = CommentTarget{Path: "first.py", WholeFile: true}

func openedOnTheFileRow() []string {
	return []string{"enter"}
}

func TestFileRowIsDrawnDimAboveTheFileHeader(t *testing.T) {
	model := loadedBoard(t)

	press(t, model, openedOnTheFileRow()...)

	assertShows(t, model, "▌ "+wholeFileLabel)
}

func TestFileRowCannotBeCopiedWithTheMouseAsCode(t *testing.T) {
	screen := wrappingScreen(wrapDiff(), false, 50, 30)
	screen.drag = &dragSelection{}
	screen.drag.Press(0)

	code := screen.selectedCode()

	if code != "" {
		t.Fatalf("the file row copied as %q", code)
	}
}

func TestCommentOnTheFileRowOffersPostingTheReviewAndOfferedActionsAsOnACodeLine(t *testing.T) {
	recipient := newCommentRecipient()
	editorWrites(t, wholeFileRemark)
	model := modelWithRecipient(t, newFakeProvider(), recipient)
	onCodeLine := modelWithRecipient(t, newFakeProvider(), newCommentRecipient())

	press(t, model, append(openedOnTheFileRow(), "c")...)
	press(t, onCodeLine, append(pressToTheAddedLine(), "c")...)

	assertShows(t, model, commentQuestion, postOptionLine, reviewOptionRow, "1 "+recipient.label)
	assertShows(t, onCodeLine, commentQuestion, postOptionLine, reviewOptionRow)
}

func TestChoosingToPostAWholeFileCommentPostsItWithAWholeFileTarget(t *testing.T) {
	provider := newFakeProvider()
	editorWrites(t, wholeFileRemark)
	model := modelWithRecipient(t, provider, newCommentRecipient())

	press(t, model, append(openedOnTheFileRow(), "c", "p")...)

	assertCalls(t, provider, postCommentCall(provider.pullRequest(1), wholeFileTarget, wholeFileRemark))
	assertShows(t, model, "Comment posted on "+wholeFileTarget.label())
	assertDoesNotShow(t, model, "pending")
}

func TestWholeFileCommentAddedToTheReviewIsSubmittedWithTheReview(t *testing.T) {
	provider := newFakeProvider()
	editorWrites(t, wholeFileRemark, "Overall")
	model := loadedBoardWith(t, provider)

	press(t, model, append(openedOnTheFileRow(), "c", chooseAddToReview)...)

	assertCalls(t, provider)
	assertShows(t, model, "Added to your review (1 pending) · a submits it", "┌ pending", "│ "+wholeFileRemark)
	assertDoesNotShow(t, model, "outdated")

	press(t, model, "a", "c", "y")

	review := atFirstCommit(Review{Event: ReviewEventComment, Body: "Overall", Comments: []DraftComment{draftAt(wholeFileTarget, wholeFileRemark)}})
	assertCalls(t, provider, reviewCall(provider.pullRequest(1), review))
}

func TestCommentKeyOnAPendingWholeFileCommentEditsItInPlace(t *testing.T) {
	session := editorWrites(t, wholeFileRemark, "Reworded")
	model := loadedBoardWith(t, newFakeProvider())

	press(t, model, append(openedOnTheFileRow(), "c", chooseAddToReview, "c")...)

	if len(session.opened) != 2 || session.opened[1] != wholeFileRemark {
		t.Fatalf("the editor opened with %q", session.opened)
	}
	assertShows(t, model, "Pending comment updated.", "│ Reworded", "· 1 pending")
	assertDoesNotShow(t, model, wholeFileRemark)
}

func TestFailedWholeFileCommentIsOfferedAgainOnTheFileRow(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("PostComment", errorForTests)
	session := editorWrites(t, wholeFileRemark)
	model := loadedBoardWith(t, provider)
	press(t, model, append(openedOnTheFileRow(), "c", "p")...)

	press(t, model, "c")

	if len(session.opened) != 2 || session.opened[1] != wholeFileRemark {
		t.Fatalf("the editor opened with %q", session.opened)
	}
}

func TestWholeFileThreadFromTheProviderIsDrawnUnderTheFileRowOnlyAndNotUnderAnotherFile(t *testing.T) {
	provider := newFakeProvider()
	provider.comments = append(provider.comments, wholeFileComment())
	model := loadedBoardWith(t, provider)

	press(t, model, openedOnTheFileRow()...)

	fileRow, thread, header := rowOf(t, model, wholeFileLabel), rowOf(t, model, "│ "+provider.comments[3].Body), rowOf(t, model, "--- a/first.py")
	if !(fileRow < thread && thread < header) {
		t.Fatalf("the thread is not between the file row and the file header:\n%s", view(model))
	}

	press(t, model, "j")

	assertDoesNotShow(t, model, provider.comments[3].Body)
}

func TestCommentOnAWholeFileThreadRepliesToIt(t *testing.T) {
	provider := newFakeProvider()
	provider.comments = append(provider.comments, wholeFileComment())
	root := provider.comments[3]
	editorWrites(t, "Agreed.")
	model := loadedBoardWith(t, provider)

	press(t, model, "enter", "down", "c")

	target := CommentTarget{Path: root.Path, WholeFile: true, ReplyTo: root.ID, ReplyAuthor: root.Author}
	assertCalls(t, provider, postCommentCall(provider.pullRequest(1), target, "Agreed."))
}

func TestGroupThreadsKeepsWholeFileCommentsAndStillDropsOutdatedLineComments(t *testing.T) {
	whole := ReviewComment{ID: 1, Path: "first.py", WholeFile: true}
	outdated := ReviewComment{ID: 2, Path: "first.py", Side: CommentSideOld}
	reply := ReviewComment{ID: 3, InReplyTo: whole.ID, Path: "first.py", WholeFile: true}

	threads := groupThreads([]ReviewComment{whole, outdated, reply})

	found := threads[wholeFileThreadKey("first.py")]
	if len(threads) != 1 || len(found) != 1 || found[0].root.ID != whole.ID || len(found[0].replies) != 1 {
		t.Fatalf("threads = %+v", threads)
	}
}

func rowOf(t *testing.T, model *plugin.Model, text string) int {
	t.Helper()
	for index, line := range strings.Split(view(model), "\n") {
		if strings.Contains(line, text) {
			return index
		}
	}
	t.Fatalf("no line contains %q:\n%s", text, view(model))
	return -1
}

func wholeFileComment() ReviewComment {
	return ReviewComment{ID: 20, Path: "first.py", WholeFile: true, Author: "reviewer", Body: "This file does too much.", CreatedAt: time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)}
}
