package github

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// Diff returns the diff with the head commit it belongs to. The head commit is read before and
// after the diff, and the diff is fetched again once when a push landed in between, so that the
// commit is not older than the diff it is returned with.
func (github *provider) Diff(pr pullrequests.PullRequest) (string, string, error) {
	before, err := headCommitOf(pr)
	if err != nil {
		return "", "", err
	}
	output, err := shell.Run("gh", "pr", "diff", pr.URL)
	if err != nil {
		return "", "", err
	}
	after, err := headCommitOf(pr)
	if err != nil {
		return "", "", err
	}
	if after != before {
		if output, err = shell.Run("gh", "pr", "diff", pr.URL); err != nil {
			return "", "", err
		}
	}
	return string(output), after, nil
}

func headCommitOf(pr pullrequests.PullRequest) (string, error) {
	output, err := shell.Run("gh", "pr", "view", pr.URL, "--json", "headRefOid", "--jq", ".headRefOid")
	return strings.TrimSpace(string(output)), err
}

// ChangedFiles lists the files the pull request touches that still exist on its branch.
func (github *provider) ChangedFiles(pr pullrequests.PullRequest) ([]string, error) {
	output, err := shell.Run("gh", "api", apiEndpoint(pr)+"/files?per_page=100")
	if err != nil {
		return nil, err
	}
	var files []struct {
		Filename string
		Status   string
	}
	if err := json.Unmarshal(output, &files); err != nil {
		return nil, err
	}
	var names []string
	for _, file := range files {
		if file.Status != "removed" {
			names = append(names, file.Filename)
		}
	}
	return names, nil
}

func (github *provider) Description(pr pullrequests.PullRequest) (pullrequests.Description, error) {
	output, err := shell.Run("gh", "api", apiEndpoint(pr))
	if err != nil {
		return pullrequests.Description{}, err
	}
	var response struct{ Title, Body string }
	if err := json.Unmarshal(output, &response); err != nil {
		return pullrequests.Description{}, err
	}
	return pullrequests.Description{Title: response.Title, Body: strings.ReplaceAll(response.Body, "\r\n", "\n")}, nil
}

// sendJSON sends the payload as a JSON file so that gh passes it through untouched.
func sendJSON(method, endpoint string, payload any) error {
	_, err := requestJSON(method, endpoint, payload)
	return err
}

// requestJSON is sendJSON for a caller that needs the response.
func requestJSON(method, endpoint string, payload any) ([]byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp("", "prs-request-*.json")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(encoded); err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	return shell.Run("gh", "api", "--method", method, endpoint, "--input", file.Name())
}

// graphQLMutation sends a query with its variables as a JSON body, so that comment text needs no
// escaping, and returns the response's data. GitHub reports some failures as an errors list in
// an otherwise successful response, which this turns into an error.
func graphQLMutation(query string, variables map[string]any) (json.RawMessage, error) {
	output, err := requestJSON("POST", "graphql", map[string]any{"query": query, "variables": variables})
	if err != nil {
		return nil, err
	}
	var response struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, err
	}
	if len(response.Errors) > 0 {
		messages := make([]string, len(response.Errors))
		for index, graphQLError := range response.Errors {
			messages[index] = graphQLError.Message
		}
		return nil, fmt.Errorf("github: %s", strings.Join(messages, "; "))
	}
	return response.Data, nil
}

func (github *provider) SaveDescription(pr pullrequests.PullRequest, description pullrequests.Description) error {
	return sendJSON("PATCH", apiEndpoint(pr), map[string]string{"title": description.Title, "body": description.Body})
}

func sideFrom(text string) pullrequests.CommentSide {
	if text == "LEFT" {
		return pullrequests.CommentSideOld
	}
	return pullrequests.CommentSideNew
}

func sideText(side pullrequests.CommentSide) string {
	if side == pullrequests.CommentSideOld {
		return "LEFT"
	}
	return "RIGHT"
}

// listEach fetches every page of a list endpoint. It asks for --jq '.[]' because the pages of a
// plain --paginate are several JSON arrays back to back, where this prints one value for each element.
func listEach[Element any](endpoint string) ([]Element, error) {
	output, err := shell.Run("gh", "api", "--paginate", endpoint, "--jq", ".[]")
	if err != nil {
		return nil, err
	}
	var elements []Element
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var element Element
		err := decoder.Decode(&element)
		if err == io.EOF {
			return elements, nil
		}
		if err != nil {
			return nil, err
		}
		elements = append(elements, element)
	}
}

func (github *provider) Comments(pr pullrequests.PullRequest) ([]pullrequests.ReviewComment, error) {
	response, err := listEach[struct {
		ID          int64
		InReplyTo   int64 `json:"in_reply_to_id"`
		Path        string
		Line        int
		Side        string
		SubjectType string `json:"subject_type"`
		User        struct{ Login string }
		Body        string
		CreatedAt   time.Time `json:"created_at"`
	}](apiEndpoint(pr) + "/comments?per_page=100")
	if err != nil {
		return nil, err
	}
	var comments []pullrequests.ReviewComment
	for _, comment := range response {
		comments = append(comments, pullrequests.ReviewComment{
			ID:        comment.ID,
			InReplyTo: comment.InReplyTo,
			Path:      comment.Path,
			Line:      comment.Line,
			Side:      sideFrom(comment.Side),
			WholeFile: comment.SubjectType == "file",
			Author:    comment.User.Login,
			Body:      comment.Body,
			CreatedAt: comment.CreatedAt,
		})
	}
	return comments, nil
}

func (github *provider) PostComment(pr pullrequests.PullRequest, target pullrequests.CommentTarget, body string) error {
	if target.Conversation {
		return sendJSON("POST", fmt.Sprintf("repos/%s/issues/%d/comments", pr.Repository.FullName(), pr.Number), map[string]string{"body": body})
	}
	if target.ReplyTo != 0 {
		return sendJSON("POST", apiEndpoint(pr)+"/comments", map[string]any{"body": body, "in_reply_to": target.ReplyTo})
	}
	fields := map[string]any{"body": body, "commit_id": pr.HeadCommit, "path": target.Path}
	if target.WholeFile {
		fields["subject_type"] = "file"
	} else {
		fields["line"] = target.Line
		fields["side"] = sideText(target.Side)
	}
	return sendJSON("POST", apiEndpoint(pr)+"/comments", fields)
}

func (github *provider) SetDraft(pr pullrequests.PullRequest, draft bool) error {
	command := []string{"gh", "pr", "ready", pr.URL}
	if draft {
		command = append(command, "--undo")
	}
	_, err := shell.Run(command...)
	return err
}

func (github *provider) SetAutoMerge(pr pullrequests.PullRequest, enabled bool) error {
	command := []string{"gh", "pr", "merge", pr.URL, "--disable-auto"}
	if enabled {
		command = []string{"gh", "pr", "merge", pr.URL, "--auto", "--squash"}
	}
	_, err := shell.Run(command...)
	return err
}

func (github *provider) Merge(pr pullrequests.PullRequest) error {
	_, err := shell.Run("gh", "pr", "merge", pr.URL, "--squash")
	return err
}

func reviewEventText(event pullrequests.ReviewEvent) string {
	switch event {
	case pullrequests.ReviewEventRequestChanges:
		return "REQUEST_CHANGES"
	case pullrequests.ReviewEventComment:
		return "COMMENT"
	}
	return "APPROVE"
}

func (github *provider) SubmitReview(pr pullrequests.PullRequest, review pullrequests.Review) error {
	if slices.ContainsFunc(review.Comments, func(comment pullrequests.DraftComment) bool { return comment.WholeFile }) {
		return submitReviewWithWholeFileComments(pr, review)
	}
	// The commit is left out so that GitHub reviews the latest one, whose line numbers are the
	// ones the diff screen shows.
	payload := map[string]any{"event": reviewEventText(review.Event)}
	if review.Body != "" {
		payload["body"] = review.Body
	}
	if len(review.Comments) > 0 {
		comments := make([]map[string]any, len(review.Comments))
		for index, comment := range review.Comments {
			comments[index] = lineCommentFields(comment)
		}
		payload["comments"] = comments
	}
	return sendJSON("POST", apiEndpoint(pr)+"/reviews", payload)
}

// lineCommentFields is a line comment as both the review endpoint and a review thread take it.
func lineCommentFields(comment pullrequests.DraftComment) map[string]any {
	return map[string]any{"path": comment.Path, "line": comment.Line, "side": sideText(comment.Side), "body": comment.Body}
}

// submitReviewWithWholeFileComments builds the review as a pending one and submits it last,
// because the endpoint that submits a review in one call takes only line comments. A review that
// fails part way is deleted, so that no half-built review is left on the pull request.
func submitReviewWithWholeFileComments(pr pullrequests.PullRequest, review pullrequests.Review) error {
	output, err := shell.Run("gh", "api", apiEndpoint(pr), "--jq", ".node_id")
	if err != nil {
		return err
	}
	var lineThreads []map[string]any
	var wholeFileComments []pullrequests.DraftComment
	for _, comment := range review.Comments {
		if comment.WholeFile {
			wholeFileComments = append(wholeFileComments, comment)
		} else {
			lineThreads = append(lineThreads, lineCommentFields(comment))
		}
	}
	data, err := graphQLMutation(`mutation($pullRequestId: ID!, $threads: [DraftPullRequestReviewThread]) {
  addPullRequestReview(input: {pullRequestId: $pullRequestId, threads: $threads}) { pullRequestReview { id } }
}`, map[string]any{"pullRequestId": strings.TrimSpace(string(output)), "threads": lineThreads})
	if err != nil {
		return err
	}
	var created struct {
		AddPullRequestReview struct{ PullRequestReview struct{ ID string } }
	}
	if err := json.Unmarshal(data, &created); err != nil {
		return err
	}
	reviewID := created.AddPullRequestReview.PullRequestReview.ID

	err = addFileThreadsAndSubmit(reviewID, wholeFileComments, review)
	if err != nil {
		_, _ = graphQLMutation(`mutation($reviewId: ID!) {
  deletePullRequestReview(input: {pullRequestReviewId: $reviewId}) { clientMutationId }
}`, map[string]any{"reviewId": reviewID})
	}
	return err
}

// addFileThreadsAndSubmit finishes a pending review that already holds its line threads.
func addFileThreadsAndSubmit(reviewID string, wholeFileComments []pullrequests.DraftComment, review pullrequests.Review) error {
	for _, comment := range wholeFileComments {
		_, err := graphQLMutation(`mutation($reviewId: ID!, $path: String!, $body: String!) {
  addPullRequestReviewThread(input: {pullRequestReviewId: $reviewId, path: $path, body: $body, subjectType: FILE}) { thread { id } }
}`, map[string]any{"reviewId": reviewID, "path": comment.Path, "body": comment.Body})
		if err != nil {
			return err
		}
	}
	variables := map[string]any{"reviewId": reviewID, "event": reviewEventText(review.Event)}
	if review.Body != "" {
		variables["body"] = review.Body
	}
	_, err := graphQLMutation(`mutation($reviewId: ID!, $event: PullRequestReviewEvent!, $body: String) {
  submitPullRequestReview(input: {pullRequestReviewId: $reviewId, event: $event, body: $body}) { pullRequestReview { id } }
}`, variables)
	return err
}

// RequestReview asks the team, whose slug is the reviewer's login, or the person.
func (github *provider) RequestReview(pr pullrequests.PullRequest, reviewer pullrequests.Reviewer) error {
	field := "reviewers[]="
	if reviewer.Team {
		field = "team_reviewers[]="
	}
	_, err := shell.Run("gh", "api", "--method", "POST", apiEndpoint(pr)+"/requested_reviewers", "-f", field+reviewer.Login)
	return err
}

// TeamMembers lists the review team's members in the repository's organization, sorted, or
// nothing when no team is configured.
func (github *provider) TeamMembers(repository pullrequests.Repository) ([]string, error) {
	if github.reviewTeam == "" {
		return nil, nil
	}
	output, err := shell.Run("gh", "api", "--paginate", "orgs/"+repository.Owner+"/teams/"+github.reviewTeam+"/members", "--jq", ".[].login")
	if err != nil {
		return nil, err
	}
	logins := strings.Fields(string(output))
	sort.Strings(logins)
	return logins, nil
}
