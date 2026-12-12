package agentplans

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// doc is what a test says about one document: apl's listing of it and the text of its file.
type doc struct {
	file, kind, title, status, updated, body string
	// branches are the branches the document is linked to.
	branches []string
	tags     []string
}

// fakeApl stands in for the apl program: each checkout has a canned listing, and the calls it
// received are recorded.
type fakeApl struct {
	mutex    sync.Mutex
	listings map[string][]byte
	// types is what "apl types --json" prints in every checkout.
	types []byte
	// setError is what "apl set" fails with, or nil when it succeeds.
	setError error
	// gitLog is what git prints for the docs branch in every checkout, and gitError is what it
	// fails with, or nil when it succeeds.
	gitLog   string
	gitError error
	// notes is what "apl log --json" prints in every checkout, and notesError is what it fails
	// with, or nil when it succeeds.
	notes      string
	notesError error
	calls      []call
	// provider stands in for the forge that hosts the docs branch.
	provider *fakeProvider
}

// fakeProvider answers from canned account names and records which emails it was asked about.
type fakeProvider struct {
	mutex        sync.Mutex
	loginByEmail map[string]string
	err          error
	asked        [][]string
}

func (provider *fakeProvider) Logins(directory string, commitByEmail map[string]string) (map[string]string, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	emails := slices.Sorted(maps.Keys(commitByEmail))
	provider.asked = append(provider.asked, emails)
	found := map[string]string{}
	for _, email := range emails {
		if login, matched := provider.loginByEmail[email]; matched {
			found[email] = login
		}
	}
	return found, provider.err
}

// gitEntry is how git log prints a commit that added the files.
func gitEntry(name, email, commit string, files ...string) string {
	return "@" + name + "\x00" + email + "\x00" + commit + "\n" + strings.Join(files, "\n") + "\n\n"
}

// defaultTypes lists the statuses of the types the tests use. The research type has none.
const defaultTypes = `{"types":[` +
	`{"name":"plan","statuses":["draft","active","completed","archived"],"defaultStatus":"draft"},` +
	`{"name":"handoff","statuses":["open","picked-up","closed"],"defaultStatus":"open"},` +
	`{"name":"research","statuses":[]}]}`

type call struct {
	directory string
	arguments []string
}

// newCheckout makes a checkout directory holding the documents' files and teaches the fake apl
// to list them.
func (apl *fakeApl) newCheckout(t *testing.T, name string, docs ...doc) string {
	t.Helper()
	path := checkoutIn(t, t.TempDir(), name)
	var files []map[string]any
	for _, example := range docs {
		file := filepath.Join(path, ".apl", example.file)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(example.body), 0o644); err != nil {
			t.Fatal(err)
		}
		tags := example.tags
		if tags == nil {
			tags = []string{}
		}
		meta := map[string]any{"title": example.title, "tags": tags, "updated": example.updated}
		if example.status != "" {
			meta["status"] = example.status
		}
		links := []map[string]any{}
		for _, branch := range example.branches {
			links = append(links, map[string]any{"branch": branch})
		}
		files = append(files, map[string]any{"file": example.file, "type": example.kind, "meta": meta, "links": links})
	}
	listing, err := json.Marshal(map[string]any{"files": files})
	if err != nil {
		t.Fatal(err)
	}
	apl.listings[path] = listing
	return path
}

// installFakeApl replaces shell.RunIn for the test. With missing set, the program is not found.
func installFakeApl(t *testing.T, missing bool) *fakeApl {
	t.Helper()
	apl := &fakeApl{listings: map[string][]byte{}, types: []byte(defaultTypes), provider: &fakeProvider{loginByEmail: map[string]string{}}}
	providers.Unregister("github")
	providers.Register("github", func() (Provider, error) { return apl.provider, nil })
	t.Cleanup(func() { providers.Unregister("github") })
	original := shell.RunIn
	t.Cleanup(func() { shell.RunIn = original })
	shell.RunIn = func(directory string, arguments ...string) ([]byte, error) {
		apl.mutex.Lock()
		defer apl.mutex.Unlock()
		apl.calls = append(apl.calls, call{directory: directory, arguments: arguments})
		if missing {
			return nil, fmt.Errorf("start apl: %w", exec.ErrNotFound)
		}
		switch {
		case arguments[0] == "git":
			return []byte(apl.gitLog), apl.gitError
		case len(arguments) > 1 && arguments[1] == "types":
			return apl.types, nil
		case len(arguments) > 1 && arguments[1] == "log":
			if apl.notes == "" {
				return []byte(`{"entries":[],"total":0}`), apl.notesError
			}
			return []byte(apl.notes), apl.notesError
		case len(arguments) > 1 && arguments[1] == "set":
			return nil, apl.setError
		}
		return apl.listings[directory], nil
	}
	return apl
}

func hostFor(t *testing.T, paths ...string) *plugin.Host {
	t.Helper()
	return hostWithConfiguration(t, `plugins = ["agent_plans"]`+"\n", []plugin.Plugin{&agentPlansPlugin{}}, paths)
}

// hostWithConfiguration builds a host from the given top-level configuration, followed by the
// editor and [agent_plans] tables for the checkouts at paths.
func hostWithConfiguration(t *testing.T, topLevel string, plugins []plugin.Plugin, paths []string) *plugin.Host {
	t.Helper()
	quoted := make([]string, len(paths))
	for index, path := range paths {
		quoted[index] = fmt.Sprintf("%q", path)
	}
	text := topLevel + "[editor]\nname = \"Test Editor\"\ncommand = [\"test-editor\", \"--wait\"]\n[agent_plans]\nrepositories = [" + strings.Join(quoted, ", ") + "]\n"
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), plugins)
	if err != nil {
		t.Fatal(err)
	}
	return host
}

func startedModel(t *testing.T, paths ...string) *plugin.Model {
	t.Helper()
	model := hostFor(t, paths...).Model()
	plugintest.Resize(t, model, 160, 40)
	plugintest.Start(t, model)
	return model
}

func screenLines(model *plugin.Model) []string {
	return strings.Split(ansi.Strip(model.View()), "\n")
}

// lineWith returns the screen line that contains the text, or "".
func lineWith(model *plugin.Model, text string) string {
	for _, line := range screenLines(model) {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func lineIndex(model *plugin.Model, text string) int {
	for index, line := range screenLines(model) {
		if strings.Contains(line, text) {
			return index
		}
	}
	return -1
}

func TestRowsOfTwoCheckoutsAreMergedNewestFirst(t *testing.T) {
	apl := installFakeApl(t, false)
	storefront := apl.newCheckout(t, "storefront",
		doc{file: "plan/a.md", kind: "plan", title: "Storefront older plan", updated: "2026-11-01"},
		doc{file: "plan/b.md", kind: "plan", title: "Storefront newest plan", updated: "2026-11-12"})
	warehouse := apl.newCheckout(t, "warehouse",
		doc{file: "plan/c.md", kind: "plan", title: "Warehouse middle plan", updated: "2026-11-05"})

	model := startedModel(t, storefront, warehouse)

	newest, middle, oldest := lineIndex(model, "Storefront newest plan"), lineIndex(model, "Warehouse middle plan"), lineIndex(model, "Storefront older plan")
	if newest < 0 || !(newest < middle && middle < oldest) {
		t.Fatalf("positions newest %d, middle %d, oldest %d:\n%s", newest, middle, oldest, strings.Join(screenLines(model), "\n"))
	}
	if line := lineWith(model, "Warehouse middle plan"); !strings.Contains(line, "warehouse") {
		t.Fatalf("the row does not name its repository: %q", line)
	}
}

func TestPullRequestCellShowsTheNumbersOfTheBodyAndCountsThoseBeyondThree(t *testing.T) {
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront",
		doc{file: "plan/many.md", kind: "plan", title: "Many pull requests", updated: "2026-11-12", body: "Landed in #40, #50, #30, #20 and #10."},
		doc{file: "plan/few.md", kind: "plan", title: "Two pull requests", updated: "2026-11-11", body: "See #7 and https://example.test/acme/storefront/pull/9."},
		doc{file: "plan/none.md", kind: "plan", title: "No pull requests", updated: "2026-11-10", body: "Nothing yet."})

	model := startedModel(t, checkout)

	if line := lineWith(model, "Many pull requests"); !strings.HasSuffix(strings.TrimSpace(line), "#50 #40 #30 +2") {
		t.Fatalf("line = %q", line)
	}
	if line := lineWith(model, "Two pull requests"); !strings.HasSuffix(strings.TrimSpace(line), "#9 #7") {
		t.Fatalf("line = %q", line)
	}
	if line := lineWith(model, "No pull requests"); strings.Contains(line, "#") {
		t.Fatalf("line = %q", line)
	}
}

func TestTagsColumnShowsTheTagsOfADocumentJoinedByCommas(t *testing.T) {
	apl := installFakeApl(t, false)
	tagged := doc{file: "plan/tagged.md", kind: "plan", title: "Tagged plan", updated: "2026-11-12", tags: []string{"billing", "release"}}
	checkout := apl.newCheckout(t, "storefront", tagged)

	model := startedModel(t, checkout)

	if line := lineWith(model, tagged.title); !strings.Contains(line, strings.Join(tagged.tags, ", ")) {
		t.Fatalf("line = %q", line)
	}
}

func TestRepositoryColumnCutsALongRepositoryNameWithAnEllipsis(t *testing.T) {
	apl := installFakeApl(t, false)
	longName := strings.Repeat("r", 30)
	titled := doc{file: "plan/titled.md", kind: "plan", title: "Titled plan", updated: "2026-11-12"}
	checkout := apl.newCheckout(t, longName, titled)

	model := startedModel(t, checkout)

	line := lineWith(model, titled.title)
	if !strings.Contains(line, strings.Repeat("r", 19)+"…") || strings.Contains(line, longName) {
		t.Fatalf("line = %q", line)
	}
}

func TestTagsColumnIsEmptyForADocumentWithoutTags(t *testing.T) {
	row := Row{Doc: Doc{Tags: nil}}

	var tags plugin.Column
	for _, column := range board(settings{}).Columns {
		if column.Header == "Tags" {
			tags = column
		}
	}

	cell := ui.PlainText(tags.Cell(row, nil))

	if cell != "" {
		t.Fatalf("cell = %q", cell)
	}
}

func TestADocumentWhoseFileCannotBeReadKeepsItsRowWithoutPullRequests(t *testing.T) {
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront", doc{file: "plan/gone.md", kind: "plan", title: "Deleted since listing", updated: "2026-11-12", body: "#5"})
	if err := os.Remove(filepath.Join(checkout, ".apl", "plan", "gone.md")); err != nil {
		t.Fatal(err)
	}

	model := startedModel(t, checkout)

	if line := lineWith(model, "Deleted since listing"); line == "" || strings.Contains(line, "#") {
		t.Fatalf("line = %q", line)
	}
}

func typeFacetModel(t *testing.T) *plugin.Model {
	t.Helper()
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront",
		doc{file: "plan/p.md", kind: "plan", title: "A plan", updated: "2026-11-12"},
		doc{file: "research/r.md", kind: "research", title: "A research note", updated: "2026-11-11"})
	return startedModel(t, checkout)
}

func TestTypeFacetStartsOnPlansOnly(t *testing.T) {
	model := typeFacetModel(t)

	if lineWith(model, "A plan") == "" || lineWith(model, "A research note") != "" {
		t.Fatalf("only the plan should be shown:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestTypeFacetShowsAnotherTypeOnceItIsSelected(t *testing.T) {
	model := typeFacetModel(t)

	// The repository facet has one option, so the type facet's options are numbers 2 and 3.
	plugintest.Press(t, model, "f", "3", "esc")

	if lineWith(model, "A research note") == "" || lineWith(model, "A plan") == "" {
		t.Fatalf("both types should be shown:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestStatusFacetListsDocumentsWithoutAStatusAsNone(t *testing.T) {
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront",
		doc{file: "plan/p.md", kind: "plan", title: "A plan", status: "active", updated: "2026-11-12"},
		doc{file: "plan/q.md", kind: "plan", title: "Another plan", updated: "2026-11-11"})

	model := startedModel(t, checkout)

	summary := lineWith(model, "Status:")
	if !strings.Contains(summary, "● active") || !strings.Contains(summary, "● none") {
		t.Fatalf("summary = %q", summary)
	}
	if lineWith(model, "A plan") == "" || lineWith(model, "Another plan") == "" {
		t.Fatalf("both plans should be shown:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestLoadFailsWithAnErrorSayingAplIsNotInstalledWhenTheProgramIsMissing(t *testing.T) {
	installFakeApl(t, true)
	checkout := checkoutIn(t, t.TempDir(), "storefront")
	var printed strings.Builder

	err := hostFor(t, checkout).PrintOnce(&printed, 120)

	if err == nil || !strings.Contains(err.Error(), "apl is not installed") {
		t.Fatalf("error = %v", err)
	}
}

func TestLoadNamesTheCheckoutWhoseListingFails(t *testing.T) {
	apl := installFakeApl(t, false)
	broken := checkoutIn(t, t.TempDir(), "storefront")
	apl.listings[broken] = []byte("not json")

	err := hostFor(t, broken).PrintOnce(&strings.Builder{}, 120)

	if err == nil || !strings.Contains(err.Error(), "storefront") {
		t.Fatalf("error = %v", err)
	}
}

func TestLoadReturnsTheDocumentsOfCheckoutsThatWorkAndAnErrorNamingTheCheckoutThatFails(t *testing.T) {
	apl := installFakeApl(t, false)
	working := apl.newCheckout(t, "storefront", doc{file: "plan/a.md", kind: "plan", title: "A plan", updated: "2026-11-12"})
	broken := checkoutIn(t, t.TempDir(), "warehouse")
	apl.listings[broken] = []byte("not json")
	loaded, err := loadSettingsFor(t, working, broken)
	if err != nil {
		t.Fatal(err)
	}

	rows, err := loaded.load()

	if len(rows) != 1 || rows[0].(Row).Doc.Title != "A plan" {
		t.Errorf("rows = %+v", rows)
	}
	if err == nil || !strings.Contains(err.Error(), "warehouse") || strings.Contains(err.Error(), "storefront") {
		t.Errorf("err = %v", err)
	}
}

func TestLoadReturnsNoRowsWhenEveryCheckoutFails(t *testing.T) {
	apl := installFakeApl(t, false)
	first := checkoutIn(t, t.TempDir(), "storefront")
	second := checkoutIn(t, t.TempDir(), "warehouse")
	apl.listings[first] = []byte("not json")
	apl.listings[second] = []byte("not json")
	loaded, err := loadSettingsFor(t, first, second)
	if err != nil {
		t.Fatal(err)
	}

	rows, err := loaded.load()

	if len(rows) != 0 || err == nil || !strings.Contains(err.Error(), "storefront") || !strings.Contains(err.Error(), "warehouse") {
		t.Errorf("rows = %+v, err = %v", rows, err)
	}
}

var gitLogArguments = []string{"git", "log", "--diff-filter=A", "--name-only", "--format=@%an%x00%ae%x00%H"}

func TestLoadRunsAplListInEachCheckoutsDirectory(t *testing.T) {
	apl := installFakeApl(t, false)
	first := apl.newCheckout(t, "storefront")
	second := apl.newCheckout(t, "warehouse")

	startedModel(t, first, second)

	// The checkouts load at the same time, so only the order within one checkout is fixed.
	expectedFirst := []call{
		{directory: first, arguments: []string{"apl", "ls", "--json"}},
		{directory: first, arguments: []string{"apl", "types", "--json"}},
		{directory: filepath.Join(first, ".apl"), arguments: gitLogArguments},
	}
	expectedSecond := []call{
		{directory: second, arguments: []string{"apl", "ls", "--json"}},
		{directory: second, arguments: []string{"apl", "types", "--json"}},
		{directory: filepath.Join(second, ".apl"), arguments: gitLogArguments},
	}
	if calls := apl.callsWithin(first); !reflect.DeepEqual(calls, expectedFirst) {
		t.Fatalf("calls in the first checkout = %v, expected %v", calls, expectedFirst)
	}
	if calls := apl.callsWithin(second); !reflect.DeepEqual(calls, expectedSecond) {
		t.Fatalf("calls in the second checkout = %v, expected %v", calls, expectedSecond)
	}
}

// letSharedListingsExpire moves the clock past the time that a listing of a checkout is shared, so
// that the next refresh lists again.
func letSharedListingsExpire(t *testing.T) {
	t.Helper()
	original := currentTime
	t.Cleanup(func() { currentTime = original })
	currentTime = func() time.Time { return original().Add(recentDocsLifetime) }
}

func TestARefreshDoesNotAskAplForTheTypesOfACheckoutAgain(t *testing.T) {
	apl := installFakeApl(t, false)
	model := startedModel(t, apl.newCheckout(t, "storefront", activePlan()))
	loadsBefore := apl.loadCount()
	letSharedListingsExpire(t)

	plugintest.Press(t, model, "r")

	if apl.loadCount() <= loadsBefore {
		t.Fatal("the refresh did not load again")
	}
	if typeCalls := apl.callsTo("types"); len(typeCalls) != 1 {
		t.Fatalf("apl types ran %d times, expected once", len(typeCalls))
	}
}

// callsWithin are the calls made in the checkout's directory or in its .apl directory, in order.
func (apl *fakeApl) callsWithin(path string) []call {
	apl.mutex.Lock()
	defer apl.mutex.Unlock()
	var within []call
	for _, received := range apl.calls {
		if received.directory == path || received.directory == filepath.Join(path, ".apl") {
			within = append(within, received)
		}
	}
	return within
}

func TestParseAuthorsCreditsTheOldestCommitThatAddedAFile(t *testing.T) {
	log := gitEntry("Newer Author", "newer@example.test", "bbb", "plan/new.md", "plan/again.md") +
		gitEntry("Older Author", "older@example.test", "aaa", "plan/old.md", "plan/again.md")

	authors := parseAuthors(log)

	newer := commitAuthor{name: "Newer Author", email: "newer@example.test", commit: "bbb"}
	older := commitAuthor{name: "Older Author", email: "older@example.test", commit: "aaa"}
	expected := map[string]commitAuthor{"plan/new.md": newer, "plan/old.md": older, "plan/again.md": older}
	if !reflect.DeepEqual(authors, expected) {
		t.Fatalf("authors = %v, expected %v", authors, expected)
	}
}

func TestAuthorColumnShowsTheAccountNameWhenTheProviderMatchedTheEmailAndTheGitNameWhenItDidNot(t *testing.T) {
	apl := installFakeApl(t, false)
	matched := doc{file: "plan/matched.md", kind: "plan", title: "Matched plan", updated: "2026-11-12"}
	unmatched := doc{file: "plan/unmatched.md", kind: "plan", title: "Unmatched plan", updated: "2026-11-11"}
	checkout := apl.newCheckout(t, "storefront", matched, unmatched)
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", matched.file) +
		gitEntry("Guest Visitor", "guest@example.test", "bbb", unmatched.file)
	apl.provider.loginByEmail["ada@example.test"] = "ada-l"

	model := startedModel(t, checkout)

	if line := lineWith(model, matched.title); !strings.Contains(line, "ada-l") || strings.Contains(line, "Ada Lovelace") {
		t.Fatalf("line = %q", line)
	}
	if line := lineWith(model, unmatched.title); !strings.Contains(line, "Guest Visitor") {
		t.Fatalf("line = %q", line)
	}
}

func TestARefreshDoesNotAskTheProviderAgainAboutEmailsItAnswered(t *testing.T) {
	apl := installFakeApl(t, false)
	matched := doc{file: "plan/matched.md", kind: "plan", title: "Matched plan", updated: "2026-11-12"}
	unmatched := doc{file: "plan/unmatched.md", kind: "plan", title: "Unmatched plan", updated: "2026-11-11"}
	checkout := apl.newCheckout(t, "storefront", matched, unmatched)
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", matched.file) +
		gitEntry("Guest Visitor", "guest@example.test", "bbb", unmatched.file)
	apl.provider.loginByEmail["ada@example.test"] = "ada-l"
	model := startedModel(t, checkout)
	loadsBefore := apl.loadCount()
	letSharedListingsExpire(t)

	plugintest.Press(t, model, "r")

	if apl.loadCount() <= loadsBefore {
		t.Fatal("the refresh did not load again")
	}
	expected := [][]string{{"ada@example.test", "guest@example.test"}}
	if !reflect.DeepEqual(apl.provider.asked, expected) {
		t.Fatalf("provider asked about %v, expected %v", apl.provider.asked, expected)
	}
}

func TestAProviderErrorLeavesGitNamesAndDoesNotFailTheLoad(t *testing.T) {
	apl := installFakeApl(t, false)
	authored := doc{file: "plan/authored.md", kind: "plan", title: "Authored plan", updated: "2026-11-12"}
	checkout := apl.newCheckout(t, "storefront", authored)
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", authored.file)
	apl.provider.err = errors.New("the forge is unreachable")

	model := startedModel(t, checkout)

	if line := lineWith(model, authored.title); !strings.Contains(line, "Ada Lovelace") {
		t.Fatalf("line = %q", line)
	}
}

func TestBoardStillLoadsDocumentsWithoutAuthorsWhenGitFails(t *testing.T) {
	apl := installFakeApl(t, false)
	authored := doc{file: "plan/authored.md", kind: "plan", title: "Authored plan", updated: "2026-11-12"}
	checkout := apl.newCheckout(t, "storefront", authored)
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", authored.file)
	apl.gitError = errors.New("not a git repository")

	model := startedModel(t, checkout)

	if line := lineWith(model, authored.title); line == "" || strings.Contains(line, "Ada Lovelace") {
		t.Fatalf("line = %q", line)
	}
}
