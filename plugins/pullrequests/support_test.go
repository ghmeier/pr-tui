package pullrequests

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/shell"
)

const testReviewTeam = "engineering"

const testViewer = "viewer"

const fixtureDiff = `diff --git a/first.py b/first.py
index 111..222 100644
--- a/first.py
+++ b/first.py
@@ -1,3 +1,4 @@
 unchanged
-removed
+added
+added again
diff --git a/old_name.py b/second/new_name.py
similarity index 90%
rename from old_name.py
rename to second/new_name.py
--- a/old_name.py
+++ b/second/new_name.py
@@ -1 +1 @@
--- looks like a header
+++ looks like a header
`

var (
	storefrontRepository = Repository{Owner: "acme", Name: "storefront"}
	billingRepository    = Repository{Owner: "acme", Name: "billing"}
	reportsRepository    = Repository{Owner: "acme", Name: "reports"}
	platformRepository   = Repository{Owner: "acme", Name: "platform"}
)

type recordedCall struct {
	method   string
	url      string
	flag     bool
	body     string
	commit   string
	title    string
	target   CommentTarget
	review   Review
	reviewer Reviewer
}

func draftCall(pr PullRequest, draft bool) recordedCall {
	return recordedCall{method: "SetDraft", url: pr.URL, flag: draft}
}

func autoMergeCall(pr PullRequest, enabled bool) recordedCall {
	return recordedCall{method: "SetAutoMerge", url: pr.URL, flag: enabled}
}

func mergeCall(pr PullRequest) recordedCall {
	return recordedCall{method: "Merge", url: pr.URL}
}

func teamReviewCall(pr PullRequest) recordedCall {
	return recordedCall{method: "RequestReview", url: pr.URL, reviewer: Reviewer{Login: testReviewTeam, Team: true}}
}

func personReviewCall(pr PullRequest, login string) recordedCall {
	return recordedCall{method: "RequestReview", url: pr.URL, reviewer: Reviewer{Login: login}}
}

func reviewCall(pr PullRequest, review Review) recordedCall {
	return recordedCall{method: "SubmitReview", url: pr.URL, review: review}
}

func saveDescriptionCall(pr PullRequest, description Description) recordedCall {
	return recordedCall{method: "SaveDescription", url: pr.URL, title: description.Title, body: description.Body}
}

func postCommentCall(pr PullRequest, target CommentTarget, body string) recordedCall {
	return recordedCall{method: "PostComment", url: pr.URL, target: target, body: body, commit: pr.HeadCommit}
}

type fakeProvider struct {
	mutex             sync.Mutex
	repositories      []Repository
	reviewTeam        string
	teamMembers       []string
	pullRequests      []PullRequest
	lineCounts        map[string]LineCount
	ciStates          map[string]CIState
	lineCountRequests map[string]int
	ciStateRequests   map[string]int
	memberRequests    map[string]int
	comments          []ReviewComment
	conversation      []ConversationEntry
	changedFiles      []string
	description       string
	diff              string
	failures          map[string]error
	calls             []recordedCall
	diffFetches       int
	diffCommit        string
	timeline          []TimelineItem
	timelineRequests  map[string]int
	whileSubmitting   func()
	listings          int
	reloaded          []string
	departed          map[string]PullRequest
}

func newFakeProvider() *fakeProvider {
	updated := func(hour int) time.Time { return time.Date(2026, 11, 10, hour, 0, 0, 0, time.UTC) }
	pullRequests := []PullRequest{
		{
			Repository: storefrontRepository, Number: 1, Title: "Draft from a person", URL: "https://example.test/storefront/1",
			Author: "person", IsDraft: true, HeadCommit: "first-commit", HeadBranch: "draft-from-a-person", BaseBranch: "main", UpdatedAt: updated(12),
		},
		{
			Repository: storefrontRepository, Number: 2, Title: "Dependency update", URL: "https://example.test/storefront/2",
			Author: "renovate", IsBot: true, HeadBranch: "renovate/dependency-update", UpdatedAt: updated(11),
		},
		{
			Repository: billingRepository, Number: 3, Title: "Ready with reviewers", URL: "https://example.test/billing/3",
			Author: "person", AutoMerge: true, HeadBranch: "ready-with-reviewers", BaseBranch: "release/2026-11", UpdatedAt: updated(10),
			RequestedUsers: []string{testViewer, "someone-else"}, RequestedTeams: []string{testReviewTeam},
		},
	}
	return &fakeProvider{
		repositories: []Repository{storefrontRepository, billingRepository, reportsRepository, platformRepository},
		reviewTeam:   testReviewTeam,
		teamMembers:  []string{"bob", testViewer, "alice", "person", "someone-else"},
		pullRequests: pullRequests,
		lineCounts:   map[string]LineCount{pullRequests[0].URL: {Additions: 12, Deletions: 3}},
		ciStates:     map[string]CIState{pullRequests[0].URL: CIStateFailing, pullRequests[2].URL: CIStateNone},
		comments: []ReviewComment{
			{ID: 10, Path: "first.py", Line: 2, Side: CommentSideNew, Author: "reviewer", Body: "Why this change?", CreatedAt: updated(9)},
			{ID: 11, InReplyTo: 10, Path: "first.py", Line: 2, Side: CommentSideNew, Author: "person", Body: "Because it was wrong.", CreatedAt: updated(9).Add(30 * time.Minute)},
			{ID: 12, Path: "first.py", Side: CommentSideNew, Author: "reviewer", Body: "Outdated remark", CreatedAt: updated(9).Add(-24 * time.Hour)},
		},
		changedFiles: []string{"kept.py", "tests/added.py"},
		description:  "Original description\n\nSecond paragraph",
		diff:         fixtureDiff,
		failures:     map[string]error{},

		lineCountRequests: map[string]int{},
		ciStateRequests:   map[string]int{},
		memberRequests:    map[string]int{},
		timelineRequests:  map[string]int{},
	}
}

func (fake *fakeProvider) pullRequest(number int) PullRequest {
	for _, pr := range fake.pullRequests {
		if pr.Number == number {
			return pr
		}
	}
	panic(fmt.Sprintf("the fixture has no pull request %d", number))
}

func (fake *fakeProvider) fail(method string, err error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.failures[method] = err
}

func (fake *fakeProvider) recorded() []recordedCall {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return slices.Clone(fake.calls)
}

func (fake *fakeProvider) fetchesOfTheDiff() int {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.diffFetches
}

func (fake *fakeProvider) change(method string, call recordedCall) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	call.method = method
	fake.calls = append(fake.calls, call)
	return fake.failures[method]
}

func (fake *fakeProvider) Repositories() []Repository { return fake.repositories }

func (fake *fakeProvider) ReviewTeam() string { return fake.reviewTeam }

func (fake *fakeProvider) TeamMembers(repository Repository) ([]string, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.memberRequests[repository.Owner]++
	if err := fake.failures["TeamMembers"]; err != nil {
		return nil, err
	}
	return slices.Clone(fake.teamMembers), nil
}

func (fake *fakeProvider) memberRequestsFor(owner string) int {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.memberRequests[owner]
}

func (fake *fakeProvider) PullRequests() ([]PullRequest, string, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.listings++
	if err := fake.failures["PullRequests"]; err != nil {
		return nil, "", err
	}
	return slices.Clone(fake.pullRequests), testViewer, nil
}

func (fake *fakeProvider) PullRequest(pr PullRequest) (PullRequest, bool, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.reloaded = append(fake.reloaded, pr.URL)
	if err := fake.failures["PullRequest"]; err != nil {
		return PullRequest{}, false, err
	}
	for _, stored := range fake.pullRequests {
		if stored.URL == pr.URL {
			return stored, true, nil
		}
	}
	if departed, found := fake.departed[pr.URL]; found {
		return departed, false, nil
	}
	return pr, false, nil
}

func (fake *fakeProvider) close(pr PullRequest, merged bool) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.pullRequests = slices.DeleteFunc(fake.pullRequests, func(open PullRequest) bool { return open.URL == pr.URL })
	pr.Merged = merged
	if fake.departed == nil {
		fake.departed = map[string]PullRequest{}
	}
	fake.departed[pr.URL] = pr
}

func (fake *fakeProvider) loads() (listings int, reloaded []string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.listings, slices.Clone(fake.reloaded)
}

func (fake *fakeProvider) LineCounts(source Repository) (map[string]LineCount, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.lineCountRequests[source.FullName()]++
	if err := fake.failures["LineCounts"]; err != nil {
		return nil, err
	}
	return fake.lineCounts, nil
}

func (fake *fakeProvider) CIStates(source Repository) (map[string]CIState, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.ciStateRequests[source.FullName()]++
	if err := fake.failures["CIStates"]; err != nil {
		return nil, err
	}
	return fake.ciStates, nil
}

func (fake *fakeProvider) Timeline(source Repository) ([]TimelineItem, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.timelineRequests[source.FullName()]++
	if err := cmp.Or(fake.failures["Timeline"], fake.failures["Timeline "+source.FullName()]); err != nil {
		return nil, err
	}
	var items []TimelineItem
	for _, item := range fake.timeline {
		if item.Repository == source {
			items = append(items, item)
		}
	}
	return items, nil
}

func (fake *fakeProvider) addToTimeline(pr PullRequest, item TimelineItem) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	item.PullRequest, item.Repository, item.Number = pr.URL, pr.Repository, pr.Number
	fake.timeline = append(fake.timeline, item)
}

func (fake *fakeProvider) timelinePolls() int {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	total := 0
	for _, count := range fake.timelineRequests {
		total += count
	}
	return total
}

func (fake *fakeProvider) Diff(pr PullRequest) (string, string, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.diffFetches++
	commit := fake.diffCommit
	if commit == "" {
		commit = pr.HeadCommit
	}
	return fake.diff, commit, fake.failures["Diff"]
}

func (fake *fakeProvider) ChangedFiles(PullRequest) ([]string, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if err := fake.failures["ChangedFiles"]; err != nil {
		return nil, err
	}
	return fake.changedFiles, nil
}

func (fake *fakeProvider) Description(pr PullRequest) (Description, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	for _, stored := range fake.pullRequests {
		if stored.URL == pr.URL {
			return Description{Title: stored.Title, Body: fake.description}, fake.failures["Description"]
		}
	}
	return Description{Title: pr.Title, Body: fake.description}, fake.failures["Description"]
}

func (fake *fakeProvider) SaveDescription(pr PullRequest, description Description) error {
	err := fake.change("SaveDescription", recordedCall{url: pr.URL, title: description.Title, body: description.Body})
	if err != nil {
		return err
	}
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	for index := range fake.pullRequests {
		if fake.pullRequests[index].URL == pr.URL {
			fake.pullRequests[index].Title = description.Title
		}
	}
	fake.description = description.Body
	return nil
}

func (fake *fakeProvider) Comments(PullRequest) ([]ReviewComment, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if err := fake.failures["Comments"]; err != nil {
		return nil, err
	}
	return fake.comments, nil
}

func (fake *fakeProvider) Conversation(PullRequest) ([]ConversationEntry, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if err := fake.failures["Conversation"]; err != nil {
		return nil, err
	}
	return fake.conversation, nil
}

func (fake *fakeProvider) PostComment(pr PullRequest, target CommentTarget, body string) error {
	return fake.change("PostComment", recordedCall{url: pr.URL, target: target, body: body, commit: pr.HeadCommit})
}

func (fake *fakeProvider) SetDraft(pr PullRequest, draft bool) error {
	err := fake.change("SetDraft", recordedCall{url: pr.URL, flag: draft})
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if err == nil {
		for index := range fake.pullRequests {
			if fake.pullRequests[index].URL == pr.URL {
				fake.pullRequests[index].IsDraft = draft
			}
		}
	}
	return err
}

func (fake *fakeProvider) SetAutoMerge(pr PullRequest, enabled bool) error {
	return fake.change("SetAutoMerge", recordedCall{url: pr.URL, flag: enabled})
}

func (fake *fakeProvider) Merge(pr PullRequest) error {
	err := fake.change("Merge", recordedCall{url: pr.URL})
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if err == nil {
		fake.pullRequests = slices.DeleteFunc(fake.pullRequests, func(stored PullRequest) bool { return stored.URL == pr.URL })
	}
	return err
}

func (fake *fakeProvider) RequestReview(pr PullRequest, reviewer Reviewer) error {
	return fake.change("RequestReview", recordedCall{url: pr.URL, reviewer: reviewer})
}

func (fake *fakeProvider) SubmitReview(pr PullRequest, review Review) error {
	if fake.whileSubmitting != nil {
		fake.whileSubmitting()
	}
	return fake.change("SubmitReview", recordedCall{url: pr.URL, review: review})
}

const (
	testCloneRoot  = "/clones"
	testEditorName = "Test Editor"
)

var testEditorCommand = []string{"test-editor", "--reuse-window"}

type setup struct {
	provider      *fakeProvider
	editorCommand []string
	arguments     []string
	others        []plugin.Plugin
	order         string
	agentTiers    string
	toolAddress   string
	now           func() time.Time
}

func newSetup(provider *fakeProvider) setup {
	return setup{provider: provider, editorCommand: testEditorCommand}
}

func (s setup) withArguments(arguments ...string) setup {
	s.arguments = arguments
	return s
}

func (s setup) withEditorCommand(command ...string) setup {
	s.editorCommand = command
	return s
}

func (s setup) withOrder(tiers ...string) setup {
	s.order = quotedList(tiers)
	return s
}

func (s setup) withAgentTiers(tiers ...string) setup {
	s.agentTiers = quotedList(tiers)
	if s.agentTiers == "" {
		s.agentTiers = " "
	}
	return s
}

func quotedList(names []string) string {
	quoted := make([]string, len(names))
	for index, name := range names {
		quoted[index] = fmt.Sprintf("%q", name)
	}
	return strings.Join(quoted, ", ")
}

func (s setup) withClock(now func() time.Time) setup {
	s.now = now
	return s
}

func (s setup) alongside(others ...plugin.Plugin) setup {
	s.others = others
	return s
}

func (s setup) configurationText() string {
	enabled := []string{fmt.Sprintf("%q", pluginName)}
	for _, other := range s.others {
		enabled = append(enabled, fmt.Sprintf("%q", other.Name()))
	}
	var command []string
	for _, word := range s.editorCommand {
		command = append(command, fmt.Sprintf("%q", word))
	}
	order := ""
	if s.order != "" {
		order = "order = [" + s.order + "]\n"
	}
	if s.agentTiers != "" {
		order += "agent_tiers = [" + strings.TrimSpace(s.agentTiers) + "]\n"
	}
	tools := ""
	if s.toolAddress != "" {
		tools = fmt.Sprintf("\n[mcp]\naddress = %q\n", s.toolAddress)
	}
	return fmt.Sprintf(`
plugins = [%s]
refresh_interval = "5m"

[editor]
name = %q
command = [%s]

[pull_requests]
provider = %q
clone_root = %q
%s%s`, strings.Join(enabled, ", "), testEditorName, strings.Join(command, ", "), s.providerName(), testCloneRoot, order, tools)
}

func (s setup) providerName() string {
	return fmt.Sprintf("fake-%p", s.provider)
}

func (s setup) host(t *testing.T) (*plugin.Host, error) {
	t.Helper()
	registerTestProvider(t, s.providerName(), func(SectionDecoder) (Provider, error) { return s.provider, nil })
	pullRequests := &pullRequestsPlugin{now: s.now}
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	pullRequests.Flags(flags)
	if err := flags.Parse(s.arguments); err != nil {
		t.Fatal(err)
	}
	file := configtest.Load(t, s.configurationText())
	return plugin.NewHost("config.toml", file, append([]plugin.Plugin{pullRequests}, s.others...))
}

func newHostFromText(t *testing.T, text string, plugins ...plugin.Plugin) (*plugin.Host, error) {
	t.Helper()
	return plugin.NewHost("config.toml", configtest.Load(t, text), plugins)
}

func (s setup) started(t *testing.T) *plugin.Model {
	t.Helper()
	host, err := s.host(t)
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Start(t, model)
	return model
}

func loadedBoardWith(t *testing.T, provider *fakeProvider) *plugin.Model {
	t.Helper()
	return newSetup(provider).started(t)
}

func loadedBoard(t *testing.T) *plugin.Model {
	t.Helper()
	return loadedBoardWith(t, newFakeProvider())
}

func keyMessage(key string) tea.KeyMsg {
	return plugintest.KeyMessage(key)
}

func press(t *testing.T, model *plugin.Model, keys ...string) {
	t.Helper()
	plugintest.Press(t, model, keys...)
}

func view(model *plugin.Model) string {
	return ansi.Strip(model.View())
}

func helpLine(model *plugin.Model) string {
	lines := strings.Split(view(model), "\n")
	return lines[len(lines)-1]
}

func lineWith(t *testing.T, model *plugin.Model, text string) string {
	t.Helper()
	for _, line := range strings.Split(view(model), "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	t.Fatalf("no line contains %q:\n%s", text, view(model))
	return ""
}

func assertShown(t *testing.T, model *plugin.Model, provider *fakeProvider, shown ...PullRequest) {
	t.Helper()
	for _, pr := range provider.pullRequests {
		listed := strings.Contains(view(model), pr.Title)
		if expected := slices.ContainsFunc(shown, func(other PullRequest) bool { return other.URL == pr.URL }); listed != expected {
			t.Fatalf("%q listed = %v, expected %v:\n%s", pr.Title, listed, expected, view(model))
		}
	}
}

func recordShell(t *testing.T) *[][]string {
	t.Helper()
	recorded := &[][]string{}
	originalRun, originalRunUntilExit, originalSystem := shell.Run, shell.RunUntilExit, shell.OperatingSystem
	record := func(arguments ...string) ([]byte, error) {
		*recorded = append(*recorded, arguments)
		return nil, nil
	}
	shell.Run, shell.RunUntilExit, shell.OperatingSystem = record, record, "darwin"
	t.Cleanup(func() {
		shell.Run, shell.RunUntilExit, shell.OperatingSystem = originalRun, originalRunUntilExit, originalSystem
	})
	return recorded
}

func assertCalls(t *testing.T, provider *fakeProvider, expected ...recordedCall) {
	t.Helper()
	calls := provider.recorded()
	if len(calls) == 0 && len(expected) == 0 {
		return
	}
	if !reflect.DeepEqual(calls, expected) {
		t.Fatalf("provider calls = %+v, expected %+v", calls, expected)
	}
}

func assertCommands(t *testing.T, recorded *[][]string, expected ...[]string) {
	t.Helper()
	if len(*recorded) == 0 && len(expected) == 0 {
		return
	}
	if !reflect.DeepEqual(*recorded, expected) {
		t.Fatalf("commands = %v, expected %v", *recorded, expected)
	}
}

type editorSession struct {
	opened []string
}

func editorWrites(t *testing.T, texts ...string) *editorSession {
	t.Helper()
	session := &editorSession{}
	original := plugin.RunEditor
	t.Cleanup(func() { plugin.RunEditor = original })
	plugin.RunEditor = func(path string, finished func(error) tea.Msg) tea.Cmd {
		return func() tea.Msg {
			opened, _ := os.ReadFile(path)
			text := texts[min(len(session.opened), len(texts)-1)]
			session.opened = append(session.opened, strings.TrimSpace(string(opened)))
			if text != "" {
				os.WriteFile(path, []byte(text), 0o600)
			}
			return finished(nil)
		}
	}
	return session
}

func providerWithRepositories(repositories ...Repository) *fakeProvider {
	provider := newFakeProvider()
	provider.repositories = repositories
	return provider
}

var errorForTests = errors.New("cannot do that")

func failShell(t *testing.T, err error) {
	t.Helper()
	originalRun, originalRunUntilExit := shell.Run, shell.RunUntilExit
	fail := func(...string) ([]byte, error) { return nil, err }
	shell.Run, shell.RunUntilExit = fail, fail
	t.Cleanup(func() { shell.Run, shell.RunUntilExit = originalRun, originalRunUntilExit })
}
