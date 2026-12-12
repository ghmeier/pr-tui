package github

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// cannedChangedFiles is what gh prints with --jq '.[]': one object for each file, across every page.
const cannedChangedFiles = `{"filename": "kept.py", "status": "modified"}
{"filename": "deleted.py", "status": "removed"}
{"filename": "tests/added.py", "status": "added"}`

// cannedComments is what gh prints with --jq '.[]': one object for each comment, across every page.
const cannedComments = `{"id": 10, "in_reply_to_id": null, "path": "first.py", "line": 2, "side": "RIGHT",
   "user": {"login": "reviewer"}, "body": "Why this change?", "created_at": "2026-11-10T09:00:00Z"}
  {"id": 11, "in_reply_to_id": 10, "path": "first.py", "line": 2, "side": "RIGHT",
   "user": {"login": "person"}, "body": "Because it was wrong.", "created_at": "2026-11-10T09:30:00Z"}
  {"id": 12, "in_reply_to_id": null, "path": "first.py", "line": null, "side": "LEFT",
   "user": {"login": "reviewer"}, "body": "Outdated remark", "created_at": "2026-11-09T09:00:00Z"}
  {"id": 13, "in_reply_to_id": null, "path": "first.py", "line": null, "side": null, "subject_type": "file",
   "user": {"login": "reviewer"}, "body": "Split this file", "created_at": "2026-11-08T09:00:00Z"}`

func TestDiffReturnsTheTextOfGhPrDiffWithTheHeadCommitItWasTakenFrom(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShellWith(t, func(arguments []string) ([]byte, error) {
		if arguments[2] == "view" {
			return []byte("abc123\n"), nil
		}
		return []byte("diff --git a/x b/x\n"), nil
	})

	text, headCommit, err := providerFor(storefront).Diff(pr)

	if err != nil || text != "diff --git a/x b/x\n" || headCommit != "abc123" {
		t.Fatalf("text = %q, headCommit = %q, err = %v", text, headCommit, err)
	}
	stub.assertCommandsInAnyOrder(t,
		[]string{"gh", "pr", "view", pr.URL, "--json", "headRefOid", "--jq", ".headRefOid"},
		[]string{"gh", "pr", "diff", pr.URL},
	)
}

func TestChangedFilesListsOnlyFilesThatStillExistOnTheBranch(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShell(t, cannedChangedFiles)

	files, err := providerFor(partners).ChangedFiles(pr)

	if expected := []string{"kept.py", "tests/added.py"}; err != nil || !reflect.DeepEqual(files, expected) {
		t.Fatalf("files = %v, err = %v, expected %v", files, err, expected)
	}
	stub.assertCommands(t, []string{"gh", "api", "--paginate", "repos/" + partners.FullName() + "/pulls/7/files?per_page=100", "--jq", ".[]"})
}

func TestDescriptionReadsTheTitleAndTheBodyWithUnixLineEndings(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShell(t, `{"title": "Original title", "body": "Original description\r\n\r\nSecond paragraph"}`)

	description, err := providerFor(partners).Description(pr)

	expected := pullrequests.Description{Title: "Original title", Body: "Original description\n\nSecond paragraph"}
	if err != nil || description != expected {
		t.Fatalf("description = %+v, err = %v, expected %+v", description, err, expected)
	}
	stub.assertCommands(t, []string{"gh", "api", "repos/" + partners.FullName() + "/pulls/7"})
}

func TestSaveDescriptionPatchesTheTitleAndTheBodyThroughAJSONFileOnTheOwnersRepository(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShell(t, "")

	err := providerFor(partners).SaveDescription(pr, pullrequests.Description{Title: "Edited title", Body: "Edited \"description\""})

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "api", "--method", "PATCH", "repos/" + partners.FullName() + "/pulls/7"})
	stub.assertInputs(t, `{"body":"Edited \"description\"","title":"Edited title"}`)
}

func TestCommentsReadAuthorSideAndThreading(t *testing.T) {
	stub := stubShell(t, cannedComments)

	comments, err := providerFor(storefront).Comments(fixturePullRequest(storefront))

	expected := []pullrequests.ReviewComment{
		{ID: 10, Path: "first.py", Line: 2, Side: pullrequests.CommentSideNew, Author: "reviewer", Body: "Why this change?",
			CreatedAt: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)},
		{ID: 11, InReplyTo: 10, Path: "first.py", Line: 2, Side: pullrequests.CommentSideNew, Author: "person", Body: "Because it was wrong.",
			CreatedAt: time.Date(2026, 11, 10, 9, 30, 0, 0, time.UTC)},
		{ID: 12, Path: "first.py", Line: 0, Side: pullrequests.CommentSideOld, Author: "reviewer", Body: "Outdated remark",
			CreatedAt: time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)},
		{ID: 13, Path: "first.py", WholeFile: true, Author: "reviewer", Body: "Split this file",
			CreatedAt: time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)},
	}
	if err != nil || !reflect.DeepEqual(comments, expected) {
		t.Fatalf("comments = %+v, err = %v, expected %+v", comments, err, expected)
	}
	stub.assertCommands(t, []string{"gh", "api", "--paginate", "repos/" + storefront.FullName() + "/pulls/7/comments?per_page=100", "--jq", ".[]"})
}

func TestPostCommentOnTheNewSideSendsTheHeadCommitAndRight(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShell(t, "")
	target := pullrequests.CommentTarget{Path: "first.py", Line: 2, Side: pullrequests.CommentSideNew}

	err := providerFor(partners).PostComment(pr, target, "Looks good")

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "api", "--method", "POST", "repos/" + partners.FullName() + "/pulls/7/comments"})
	stub.assertInputs(t, `{"body":"Looks good","commit_id":"`+pr.HeadCommit+`","line":2,"path":"first.py","side":"RIGHT"}`)
}

func TestPostCommentOnTheOldSideSendsLeft(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")
	target := pullrequests.CommentTarget{Path: "first.py", Line: 2, Side: pullrequests.CommentSideOld}

	err := providerFor(storefront).PostComment(pr, target, "Why remove this?")

	if err != nil {
		t.Fatal(err)
	}
	stub.assertInputs(t, `{"body":"Why remove this?","commit_id":"`+pr.HeadCommit+`","line":2,"path":"first.py","side":"LEFT"}`)
}

func TestPostCommentOnAWholeFileSendsTheHeadCommitAndTheFileSubjectWithoutALine(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShell(t, "")
	target := pullrequests.CommentTarget{Path: "first.py", WholeFile: true}

	err := providerFor(partners).PostComment(pr, target, "Split this file")

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "api", "--method", "POST", "repos/" + partners.FullName() + "/pulls/7/comments"})
	stub.assertInputs(t, `{"body":"Split this file","commit_id":"`+pr.HeadCommit+`","path":"first.py","subject_type":"file"}`)
}

func TestPostCommentAsAReplySendsOnlyTheBodyAndTheCommentItAnswers(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")
	target := pullrequests.CommentTarget{Path: "first.py", Line: 2, ReplyTo: 10, ReplyAuthor: "reviewer"}

	err := providerFor(storefront).PostComment(pr, target, "Thanks")

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "api", "--method", "POST", "repos/" + storefront.FullName() + "/pulls/7/comments"})
	stub.assertInputs(t, `{"body":"Thanks","in_reply_to":10}`)
}

func TestPostCommentOnTheConversationSendsOnlyTheBodyToTheIssueComments(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")
	target := pullrequests.CommentTarget{Conversation: true, ReplyAuthor: "reviewer"}

	err := providerFor(storefront).PostComment(pr, target, "@reviewer thanks")

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "api", "--method", "POST", "repos/" + storefront.FullName() + "/issues/7/comments"})
	stub.assertInputs(t, `{"body":"@reviewer thanks"}`)
}

func TestSetDraftFalseMarksThePullRequestReady(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")

	err := providerFor(storefront).SetDraft(pr, false)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "pr", "ready", pr.URL})
}

func TestSetDraftTrueConvertsThePullRequestBackToDraft(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")

	err := providerFor(storefront).SetDraft(pr, true)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "pr", "ready", pr.URL, "--undo"})
}

func TestSetAutoMergeEnablesSquashAutoMerge(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")

	err := providerFor(storefront).SetAutoMerge(pr, true)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "pr", "merge", pr.URL, "--auto", "--squash"})
}

func TestSetAutoMergeDisablesAutoMerge(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")

	err := providerFor(storefront).SetAutoMerge(pr, false)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "pr", "merge", pr.URL, "--disable-auto"})
}

func TestMergeSquashMergesThePullRequestByItsUrl(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")

	err := providerFor(storefront).Merge(pr)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "pr", "merge", pr.URL, "--squash"})
}

func TestRequestReviewFromTheTeamSendsItsSlugAsATeamReviewer(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShell(t, "")

	err := providerFor(partners).RequestReview(pr, pullrequests.Reviewer{Login: reviewTeamName, Team: true})

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{
		"gh", "api", "--method", "POST", "repos/" + partners.FullName() + "/pulls/7/requested_reviewers",
		"-f", "team_reviewers[]=" + reviewTeamName,
	})
}

func TestRequestReviewFromAPersonSendsTheirLoginAsAReviewer(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShell(t, "")

	err := providerFor(partners).RequestReview(pr, pullrequests.Reviewer{Login: "alice"})

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{
		"gh", "api", "--method", "POST", "repos/" + partners.FullName() + "/pulls/7/requested_reviewers",
		"-f", "reviewers[]=alice",
	})
}

func TestTeamMembersAreListedFromTheOrganizationOfTheRepositoryAndSorted(t *testing.T) {
	stub := stubShell(t, "carol\nalice\nbob\n")

	members, err := providerFor(partners).TeamMembers(partners)

	if err != nil {
		t.Fatal(err)
	}
	if expected := []string{"alice", "bob", "carol"}; !reflect.DeepEqual(members, expected) {
		t.Fatalf("members = %v, expected %v", members, expected)
	}
	stub.assertCommands(t, []string{
		"gh", "api", "--paginate", "orgs/" + partners.Owner + "/teams/" + reviewTeamName + "/members", "--jq", ".[].login",
	})
}

func TestTeamMembersAreNotListedWithoutAReviewTeam(t *testing.T) {
	stub := stubShell(t, "alice\n")
	withoutTeam := &provider{repositories: []pullrequests.Repository{partners}}

	members, err := withoutTeam.TeamMembers(partners)

	if err != nil || members != nil {
		t.Fatalf("members = %v, err = %v", members, err)
	}
	stub.assertCommands(t)
}

func TestSubmitReviewOfAnApprovalWithoutABodyOrCommentsSendsOnlyTheEvent(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")

	err := providerFor(storefront).SubmitReview(pr, pullrequests.Review{Event: pullrequests.ReviewEventApprove})

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "api", "--method", "POST", "repos/" + storefront.FullName() + "/pulls/7/reviews"})
	stub.assertInputs(t, `{"event":"APPROVE"}`)
}

func TestSubmitReviewThatRequestsChangesSendsTheBodyAndEachCommentWithItsSide(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShell(t, "")
	review := pullrequests.Review{
		Event: pullrequests.ReviewEventRequestChanges,
		Body:  "Please fix \"these\"",
		Comments: []pullrequests.DraftComment{
			{Path: "first.py", Line: 2, Side: pullrequests.CommentSideNew, Body: "Added line"},
			{Path: "first.py", Line: 1, Side: pullrequests.CommentSideOld, Body: "Removed line"},
		},
	}

	err := providerFor(partners).SubmitReview(pr, review)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "api", "--method", "POST", "repos/" + partners.FullName() + "/pulls/7/reviews"})
	stub.assertInputs(t, `{"body":"Please fix \"these\"","comments":[`+
		`{"body":"Added line","line":2,"path":"first.py","side":"RIGHT"},`+
		`{"body":"Removed line","line":1,"path":"first.py","side":"LEFT"}],`+
		`"event":"REQUEST_CHANGES"}`)
}

func TestSubmitReviewNamesTheCommitTheCommentsWereWrittenAgainst(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")
	review := pullrequests.Review{
		Event:    pullrequests.ReviewEventComment,
		Comments: []pullrequests.DraftComment{{Path: "first.py", Line: 2, Side: pullrequests.CommentSideNew, Body: "Added line", Commit: "written-against"}},
		Commit:   "written-against",
	}

	err := providerFor(storefront).SubmitReview(pr, review)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertInputs(t, `{"comments":[{"body":"Added line","line":2,"path":"first.py","side":"RIGHT"}],"commit_id":"written-against","event":"COMMENT"}`)
}

func TestSubmitReviewThatOnlyCommentsSendsTheCommentEvent(t *testing.T) {
	pr := fixturePullRequest(storefront)
	stub := stubShell(t, "")

	err := providerFor(storefront).SubmitReview(pr, pullrequests.Review{Event: pullrequests.ReviewEventComment, Body: "Thoughts"})

	if err != nil {
		t.Fatal(err)
	}
	stub.assertInputs(t, `{"body":"Thoughts","event":"COMMENT"}`)
}

// wholeFileReview is a review with a line comment and a whole-file comment.
func wholeFileReview() pullrequests.Review {
	return pullrequests.Review{
		Event: pullrequests.ReviewEventRequestChanges,
		Body:  "Please fix \"these\"",
		Comments: []pullrequests.DraftComment{
			{Path: "first.py", Line: 2, Side: pullrequests.CommentSideNew, Body: "Added line"},
			{Path: "second.py", WholeFile: true, Side: pullrequests.CommentSideNew, Body: "Split \"this\" up"},
		},
	}
}

// answerReviewMutations answers a pull request's node id and then each mutation as GitHub does.
// failingMutation is the number, from 1, of the mutation that fails, or 0 for none.
func answerReviewMutations(failingMutation int, failure error) func([]string) ([]byte, error) {
	mutations := 0
	return func(arguments []string) ([]byte, error) {
		if arguments[len(arguments)-1] == ".node_id" {
			return []byte("PR_node\n"), nil
		}
		mutations++
		if mutations == failingMutation {
			return nil, failure
		}
		return []byte(`{"data":{"addPullRequestReview":{"pullRequestReview":{"id":"REVIEW_node"}}}}`), nil
	}
}

func TestSubmitReviewWithAWholeFileCommentBuildsAPendingReviewAddsTheFileThreadAndSubmitsIt(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShellWith(t, answerReviewMutations(0, nil))

	err := providerFor(partners).SubmitReview(pr, wholeFileReview())

	if err != nil {
		t.Fatal(err)
	}
	graphQL := []string{"gh", "api", "--method", "POST", "graphql"}
	stub.assertCommands(t,
		[]string{"gh", "api", "repos/" + partners.FullName() + "/pulls/7", "--jq", ".node_id"},
		graphQL, graphQL, graphQL)
	checks := [][]string{
		{"addPullRequestReview(", `"pullRequestId":"PR_node"`, `"threads":[{"body":"Added line","line":2,"path":"first.py","side":"RIGHT"}]`},
		{"addPullRequestReviewThread(", "subjectType: FILE", `"reviewId":"REVIEW_node"`, `"path":"second.py"`, `"body":"Split \"this\" up"`},
		{"submitPullRequestReview(", `"event":"REQUEST_CHANGES"`, `"reviewId":"REVIEW_node"`, `"body":"Please fix \"these\""`},
	}
	for index, parts := range checks {
		if !containsAll(stub.inputs[index], parts...) {
			t.Errorf("input %d = %s, expected it to contain %q", index, stub.inputs[index], parts)
		}
	}
}

func TestSubmitReviewWithAWholeFileCommentCreatesThePendingReviewOnTheCommentsCommit(t *testing.T) {
	pr := fixturePullRequest(partners)
	stub := stubShellWith(t, answerReviewMutations(0, nil))
	review := wholeFileReview()
	review.Commit = "written-against"

	err := providerFor(partners).SubmitReview(pr, review)

	if err != nil {
		t.Fatal(err)
	}
	if !containsAll(stub.inputs[0], "addPullRequestReview(", `"commitOid":"written-against"`) {
		t.Errorf("input = %s, expected it to name the commit", stub.inputs[0])
	}
}

func TestSubmitReviewDeletesThePendingReviewAndReturnsTheErrorWhenTheFileThreadFails(t *testing.T) {
	pr := fixturePullRequest(partners)
	failure := errors.New("thread rejected")
	stub := stubShellWith(t, answerReviewMutations(2, failure))

	err := providerFor(partners).SubmitReview(pr, wholeFileReview())

	if err != failure {
		t.Fatalf("error = %v, expected the thread failure", err)
	}
	if len(stub.inputs) != 3 || !containsAll(stub.inputs[2], "deletePullRequestReview(", `"reviewId":"REVIEW_node"`) {
		t.Fatalf("inputs = %v, expected the pending review to be deleted last", stub.inputs)
	}
}

func TestSubmitReviewReturnsAGraphQLErrorThatCameWithASuccessfulResponse(t *testing.T) {
	pr := fixturePullRequest(partners)
	stubShellWith(t, func(arguments []string) ([]byte, error) {
		if arguments[len(arguments)-1] == ".node_id" {
			return []byte("PR_node"), nil
		}
		return []byte(`{"errors":[{"message":"Could not resolve to a node"}]}`), nil
	})

	err := providerFor(partners).SubmitReview(pr, wholeFileReview())

	if err == nil || !strings.Contains(err.Error(), "Could not resolve to a node") {
		t.Fatalf("error = %v", err)
	}
}

func TestEveryMethodReturnsTheFailureOfTheCommandItRan(t *testing.T) {
	pr := fixturePullRequest(storefront)
	target := pullrequests.CommentTarget{Path: "first.py", Line: 2}
	methods := map[string]func(*provider) error{
		"PullRequests": func(p *provider) error { _, _, err := p.PullRequests(); return err },
		"LineCounts":   func(p *provider) error { _, err := p.LineCounts(storefront); return err },
		"CIStates":     func(p *provider) error { _, err := p.CIStates(storefront); return err },
		"Diff":         func(p *provider) error { _, _, err := p.Diff(pr); return err },
		"ChangedFiles": func(p *provider) error { _, err := p.ChangedFiles(pr); return err },
		"Description":  func(p *provider) error { _, err := p.Description(pr); return err },
		"SaveDescription": func(p *provider) error {
			return p.SaveDescription(pr, pullrequests.Description{Title: "title", Body: "body"})
		},
		"Comments":      func(p *provider) error { _, err := p.Comments(pr); return err },
		"Conversation":  func(p *provider) error { _, err := p.Conversation(pr); return err },
		"PostComment":   func(p *provider) error { return p.PostComment(pr, target, "body") },
		"SetDraft":      func(p *provider) error { return p.SetDraft(pr, false) },
		"SetAutoMerge":  func(p *provider) error { return p.SetAutoMerge(pr, true) },
		"Merge":         func(p *provider) error { return p.Merge(pr) },
		"SubmitReview":  func(p *provider) error { return p.SubmitReview(pr, pullrequests.Review{}) },
		"RequestReview": func(p *provider) error { return p.RequestReview(pr, pullrequests.Reviewer{Login: "alice"}) },
		"TeamMembers":   func(p *provider) error { _, err := p.TeamMembers(storefront); return err },
	}
	stubShellWith(t, func([]string) ([]byte, error) { return nil, errorFromGh })

	for name, call := range methods {
		if err := call(providerFor(storefront)); err != errorFromGh {
			t.Errorf("%s returned %v, expected the command failure", name, err)
		}
	}
}
