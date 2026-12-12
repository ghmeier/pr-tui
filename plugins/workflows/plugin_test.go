package workflows

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

const (
	allWorkflowsSection = "\n[[workflows.sections]]\ntitle = \"All\"\nkind = \"workflows\"\n"
	deploysSection      = `
[[workflows.sections]]
title = "Deploys"
workflows = ["Deploy"]
`
	nightlySection = `
[[workflows.sections]]
title = "Scheduled"
kind = "workflows"
trigger = ["schedule"]
`
)

func assertShows(t *testing.T, model *plugin.Model, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !strings.Contains(screen(model), text) {
			t.Fatalf("the screen does not show %q:%s", text, describe(model))
		}
	}
}

func assertHides(t *testing.T, model *plugin.Model, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if strings.Contains(screen(model), text) {
			t.Fatalf("the screen shows %q:%s", text, describe(model))
		}
	}
}

func TestPluginRegistersItselfUnderTheNameOfItsConfigurationTable(t *testing.T) {
	var names []string
	for _, registered := range plugin.Registered() {
		names = append(names, registered.Name())
	}

	if !strings.Contains(strings.Join(names, ","), pluginName) {
		t.Fatalf("registered plugins = %v, expected %s", names, pluginName)
	}
}

func TestSetupFailsWhenTheProviderIsNotRegistered(t *testing.T) {
	_, err := plugin.NewHost("config.toml", configtest.Load(t, "plugins = [\"workflows\"]\n[workflows]\nprovider = \"gitlab\"\n"+bothRepositories+"\n"), []plugin.Plugin{&workflowsPlugin{}})

	if err == nil || !strings.Contains(err.Error(), "[workflows] provider") || !strings.Contains(err.Error(), `"gitlab"`) {
		t.Fatalf("error = %v", err)
	}
}

func TestWithoutSectionsOneBoardListsEveryRunNewestFirstAcrossRepositories(t *testing.T) {
	provider := newFakeProvider()

	model := startedModel(t, provider, "")

	runs := provider.runs
	newest := []string{runs[storefrontRepository][1].Title, runs[billingRepository][1].Title, runs[storefrontRepository][0].Title, runs[billingRepository][0].Title}
	positions := order(model, newest...)
	if positions[0] < 0 || !(positions[0] < positions[1] && positions[1] < positions[2] && positions[2] < positions[3]) {
		t.Fatalf("positions of %v = %v:%s", newest, positions, describe(model))
	}
}

func TestEverySectionIsAPaneOfOneTabInTheOrderOfTheFile(t *testing.T) {
	model := startedModel(t, newFakeProvider(), deploysSection+nightlySection)

	titles := strings.Split(screen(model), "\n")[0]

	deploys, scheduled := strings.Index(titles, "Deploys"), strings.Index(titles, "Scheduled")
	if deploys < 0 || scheduled < deploys {
		t.Fatalf("the first line does not name both sections in order:%s", describe(model))
	}
}

func TestSectionBoardsRefreshOnTheConfiguredIntervalOfTheTableOrElseTheProgramsInterval(t *testing.T) {
	cases := map[string]struct{ configuration, shown, hidden string }{
		"configured":   {"refresh_interval = \"30s\"\n" + deploysSection, "refreshes every 30 seconds", ""},
		"unconfigured": {deploysSection, "refreshes every 3 minutes", "30 seconds"},
	}

	for name, example := range cases {
		t.Run(name, func(t *testing.T) {
			model := startedModel(t, newFakeProvider(), example.configuration)

			assertShows(t, model, example.shown)
			if example.hidden != "" {
				assertHides(t, model, example.hidden)
			}
		})
	}
}

func TestWorkflowsSectionRefreshesOnTheProgramsIntervalWhateverTheTableSays(t *testing.T) {
	model := startedModel(t, newFakeProvider(), "refresh_interval = \"30s\"\n"+nightlySection)

	assertHides(t, model, "30 seconds")
	assertShows(t, model, "refreshes every 3 minutes")
}

func TestRunsSectionIsBusyOnlyWhileARunIsQueuedOrRunning(t *testing.T) {
	board := runsBoard(newFakeProvider(), section{title: "Deploys", kind: sectionKindRuns})
	runWith := func(status RunStatus) plugin.Row {
		return RunRow{Run: Run{URL: "https://example.test/" + status.mark(), Status: status}}
	}
	finished := runWith(RunStatusSucceeded)

	for _, status := range []RunStatus{RunStatusQueued, RunStatusRunning} {
		if !board.Busy([]plugin.Row{finished, runWith(status)}) {
			t.Errorf("a %v run should make the section busy", status)
		}
	}
	for _, status := range []RunStatus{RunStatusSucceeded, RunStatusFailed, RunStatusCancelled, RunStatusSkipped} {
		if board.Busy([]plugin.Row{runWith(status)}) {
			t.Errorf("a %v run should not make the section busy", status)
		}
	}
	if board.Busy(nil) {
		t.Errorf("a section without runs should not be busy")
	}
}

func TestMergeQueueSectionIsBusyOnlyWhileTheQueueHasAnEntry(t *testing.T) {
	board := mergeQueueBoard(newFakeProvider(), section{title: "Queue", kind: sectionKindMergeQueue})

	if !board.Busy([]plugin.Row{QueueRow{Entry: QueueEntry{Number: 1}}}) || board.Busy(nil) {
		t.Fatalf("busy with an entry = %v, with none = %v", board.Busy([]plugin.Row{QueueRow{}}), board.Busy(nil))
	}
}

func TestRunsSectionKeepsOnlyTheRunsOfTheWorkflowsNamedByNameOrByFileName(t *testing.T) {
	cases := map[string]struct {
		configuration string
		shownIndex    int
	}{
		"by name":      {deploysSection, 1},
		"by file name": {"\n[[workflows.sections]]\ntitle = \"Checks\"\nworkflows = [\"checks.yml\"]\n", 0},
	}

	for name, example := range cases {
		t.Run(name, func(t *testing.T) {
			provider := newFakeProvider()
			storefrontRuns := provider.runs[storefrontRepository]

			model := startedModel(t, provider, example.configuration)

			assertShows(t, model, storefrontRuns[example.shownIndex].Title)
			assertHides(t, model, storefrontRuns[1-example.shownIndex].Title)
		})
	}
}

func TestRunsSectionKeepsOnlyTheRunsWithTheRequestedStatuses(t *testing.T) {
	provider := newFakeProvider()
	running, queued, failed := provider.runs[storefrontRepository][1], provider.runs[billingRepository][0], provider.runs[storefrontRepository][0]

	model := startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"Active\"\nstatus = [\"queued\", \"running\"]\n")

	assertShows(t, model, running.Title, queued.Title)
	assertHides(t, model, failed.Title)
}

func TestRunsSectionKeepsOnlyTheRunsWithTheRequestedTriggers(t *testing.T) {
	provider := newFakeProvider()
	scheduled, pushed := provider.runs[billingRepository][0], provider.runs[storefrontRepository][1]

	model := startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"Scheduled\"\ntrigger = [\"schedule\"]\n")

	assertShows(t, model, scheduled.Title)
	assertHides(t, model, pushed.Title)
}

func TestRunsSectionAsksTheProviderForEachRepositoryWithItsFilters(t *testing.T) {
	provider := newFakeProvider()

	startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"Failures\"\nstatus = [\"failed\"]\ntrigger = [\"push\"]\nlimit = 5\n")

	queried := map[Repository]RunQuery{}
	for _, query := range provider.recordedQueries() {
		queried[query.Repository] = query
	}
	if len(provider.recordedQueries()) != 2 {
		t.Fatalf("queries = %+v", provider.recordedQueries())
	}
	for _, repository := range []Repository{storefrontRepository, billingRepository} {
		expected := RunQuery{Repository: repository, Statuses: []RunStatus{RunStatusFailed}, Triggers: []Trigger{TriggerPush}, Limit: 5}
		if got := queried[repository]; got.WorkflowFile != "" || got.Limit != expected.Limit || len(got.Statuses) != 1 || got.Statuses[0] != RunStatusFailed || len(got.Triggers) != 1 || got.Triggers[0] != TriggerPush {
			t.Fatalf("query for %s = %+v, expected %+v", repository.FullName(), got, expected)
		}
	}
}

func TestRunsSectionWithNamedWorkflowsQueriesEachMatchingWorkflowAndNotTheWholeRepository(t *testing.T) {
	provider := newFakeProvider()

	startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"Some\"\nworkflows = [\"Deploy\", \"checks.yml\"]\nlimit = 7\n")

	queried := map[string]int{}
	for _, query := range provider.recordedQueries() {
		if query.WorkflowFile == "" || query.Limit != 7 {
			t.Fatalf("query = %+v", query)
		}
		queried[query.Repository.FullName()+"/"+query.WorkflowFile]++
	}
	expected := map[string]int{"acme/storefront/deploy.yaml": 1, "acme/storefront/checks.yml": 1}
	if !reflect.DeepEqual(queried, expected) {
		t.Fatalf("queried = %v, expected %v", queried, expected)
	}
}

func TestRunsSectionSkipsANameThatMatchesNoWorkflowOfARepositoryAndStillShowsTheOthers(t *testing.T) {
	provider := newFakeProvider()
	storefrontNightly, billingNightly := provider.runs[billingRepository][0], provider.runs[storefrontRepository][1]

	model := startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"Some\"\nworkflows = [\"Release\", \"checks.yml\"]\n")

	assertShows(t, model, provider.runs[storefrontRepository][0].Title)
	assertHides(t, model, storefrontNightly.Title, billingNightly.Title)
}

func TestRunsSectionQueriesOnlyItsOwnRepositoriesWhenItOverridesTheList(t *testing.T) {
	provider := newFakeProvider()
	billing, storefront := provider.runs[billingRepository][1], provider.runs[storefrontRepository][1]

	model := startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"Billing\"\nrepositories = [\"acme/billing\"]\n")

	assertShows(t, model, billing.Title)
	assertHides(t, model, storefront.Title)
	for _, query := range provider.recordedQueries() {
		if query.Repository != billingRepository {
			t.Fatalf("queried %s", query.Repository.FullName())
		}
	}
}

func TestRunsSectionFailsToLoadWhenAnyRepositoryFails(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("Runs"+billingRepository.Name, errorForTests)
	configured := section{title: "Recent runs", repositories: []Repository{storefrontRepository, billingRepository}, limit: defaultLimit}

	rows, err := loadRuns(provider, configured)

	if err != errorForTests || rows != nil {
		t.Fatalf("rows = %v, error = %v", rows, err)
	}
}

func TestRunsBoardShowsEachColumnOfARun(t *testing.T) {
	provider := newFakeProvider()
	failed := provider.runs[storefrontRepository][0]

	model := startedModel(t, provider, "")

	line := lineWith(model, failed.Title)
	for _, expected := range []string{failed.Repository.Name, failed.Workflow, failed.Branch, TriggerPullRequest.word(), RunStatusFailed.mark(), "12m"} {
		if !strings.Contains(line, expected) {
			t.Fatalf("the row %q does not show %q", line, expected)
		}
	}
}

func TestWorkflowsSectionKeepsOnlyTheWorkflowsWithTheTrigger(t *testing.T) {
	provider := newFakeProvider()

	model := startedModel(t, provider, nightlySection)

	assertShows(t, model, "Nightly")
	assertHides(t, model, "Deploy", "Checks", "Release")
}

func TestWorkflowsSectionKeepsOnlyTheNamedWorkflows(t *testing.T) {
	model := startedModel(t, newFakeProvider(), "\n[[workflows.sections]]\ntitle = \"Some\"\nkind = \"workflows\"\nworkflows = [\"release.yaml\"]\n")

	assertShows(t, model, "Release")
	assertHides(t, model, "Nightly", "Deploy")
}

func TestWorkflowsBoardShowsAllTheSchedulesOfAWorkflowAndTheLastRunOfEachOrNever(t *testing.T) {
	provider := newFakeProvider()
	nightly := provider.workflows[storefrontRepository][2]

	model := startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"All\"\nkind = \"workflows\"\n")

	if line := lineWith(model, nightly.Schedules[0]); !strings.Contains(line, strings.Join(nightly.Schedules, ", ")) {
		t.Fatalf("the row %q does not show the schedules", line)
	}
	if line := lineWith(model, "Release"); strings.Contains(line, "0 6") {
		t.Fatalf("the row %q shows the schedule of another workflow", line)
	}

	if line := lineWith(model, "Checks"); !strings.Contains(line, RunStatusFailed.mark()) {
		t.Fatalf("the row %q does not show the failed mark", line)
	}
	if line := lineWith(model, "Release"); !strings.Contains(line, "never") || strings.Contains(line, "…") {
		t.Fatalf("the row %q does not say the workflow never ran", line)
	}
}

func TestLastRunColumnAsksForRecentRunsOncePerRepositoryAndForAWorkflowOnlyWhenItIsMissingFromThem(t *testing.T) {
	provider := newFakeProvider()
	checks := provider.workflows[storefrontRepository][1]
	provider.outsideRecentRuns[latestRunKey(checks)] = true

	startedModel(t, provider, allWorkflowsSection)

	repositories := provider.recentRunRepositories()
	slices.SortFunc(repositories, func(left, right Repository) int { return strings.Compare(left.Name, right.Name) })
	if !slices.Equal(repositories, []Repository{billingRepository, storefrontRepository}) {
		t.Fatalf("recent runs were asked for %v", repositories)
	}
	lookups := provider.latestRunWorkflows()
	expected := []string{
		latestRunKey(checks),
		latestRunKey(provider.workflows[storefrontRepository][2]),
		latestRunKey(provider.workflows[billingRepository][1]),
	}
	slices.Sort(lookups)
	slices.Sort(expected)
	if !slices.Equal(lookups, expected) {
		t.Fatalf("latest runs were asked for %v, expected %v", lookups, expected)
	}
}

func TestLastRunColumnDoesNotAskAgainWithinTheHourForAWorkflowThatNeverRan(t *testing.T) {
	provider := newFakeProvider()
	model := startedModel(t, provider, allWorkflowsSection)
	firstLookups := len(provider.latestRunWorkflows())

	plugintest.Press(t, model, "r")

	if firstLookups == 0 || len(provider.latestRunWorkflows()) != firstLookups {
		t.Fatalf("latest runs were asked for %d times, then %d", firstLookups, len(provider.latestRunWorkflows()))
	}
}

func TestLatestRunFallbacksAskAgainOnceAnAnswerIsAnHourOld(t *testing.T) {
	provider := newFakeProvider()
	workflow := provider.workflows[billingRepository][1]
	fallbacks := newLatestRunFallbacks(provider)
	now := time.Now()
	fallbacks.now = func() time.Time { return now }

	fallbacks.latestRun(workflow)
	now = now.Add(latestRunAnswerLifetime - time.Second)
	fallbacks.latestRun(workflow)
	now = now.Add(time.Second)
	fallbacks.latestRun(workflow)

	if lookups := provider.latestRunWorkflows(); len(lookups) != 2 {
		t.Fatalf("latest runs were asked for %v", lookups)
	}
}

type slowLatestRuns struct {
	Provider
	mutex    sync.Mutex
	inFlight int
	most     int
}

func (slow *slowLatestRuns) LatestRun(workflow Workflow) (Run, bool, error) {
	slow.mutex.Lock()
	slow.inFlight++
	slow.most = max(slow.most, slow.inFlight)
	slow.mutex.Unlock()
	time.Sleep(10 * time.Millisecond)
	slow.mutex.Lock()
	slow.inFlight--
	slow.mutex.Unlock()
	return Run{}, false, nil
}

func TestLatestRunFallbacksLookUpNoMoreWorkflowsAtOnceThanTheBound(t *testing.T) {
	slow := &slowLatestRuns{Provider: newFakeProvider()}
	fallbacks := newLatestRunFallbacks(slow)
	var group sync.WaitGroup
	for index := range 3 * concurrentLatestRunLookups {
		group.Go(func() {
			fallbacks.latestRun(Workflow{Repository: storefrontRepository, File: fmt.Sprintf("workflow-%d.yaml", index)})
		})
	}

	group.Wait()

	if slow.most < 1 || slow.most > concurrentLatestRunLookups {
		t.Fatalf("up to %d lookups ran at once, expected at most %d", slow.most, concurrentLatestRunLookups)
	}
}

type slowRunListings struct {
	Provider
	mutex    sync.Mutex
	inFlight int
	most     int
}

func (slow *slowRunListings) Workflows(repository Repository) ([]Workflow, error) {
	var workflows []Workflow
	for index := range 3 * concurrentWorkflowRunListings {
		workflows = append(workflows, Workflow{Repository: repository, Name: fmt.Sprintf("Workflow %d", index), File: fmt.Sprintf("workflow-%d.yaml", index)})
	}
	return workflows, nil
}

func (slow *slowRunListings) Runs(RunQuery) ([]Run, error) {
	slow.mutex.Lock()
	slow.inFlight++
	slow.most = max(slow.most, slow.inFlight)
	slow.mutex.Unlock()
	time.Sleep(10 * time.Millisecond)
	slow.mutex.Lock()
	slow.inFlight--
	slow.mutex.Unlock()
	return nil, nil
}

func TestRunsSectionListsNoMoreNamedWorkflowsAtOnceThanTheBoundAcrossRepositories(t *testing.T) {
	slow := &slowRunListings{Provider: newFakeProvider()}
	configured := section{
		title: "Some", repositories: []Repository{storefrontRepository, billingRepository}, limit: defaultLimit,
		workflows: []string{"workflow-0.yaml", "workflow-1.yaml", "workflow-2.yaml", "workflow-3.yaml", "workflow-4.yaml", "workflow-5.yaml", "workflow-6.yaml", "workflow-7.yaml"},
	}

	_, err := loadRuns(slow, configured)

	if err != nil || slow.most < 1 || slow.most > concurrentWorkflowRunListings {
		t.Fatalf("up to %d listings ran at once, expected at most %d, error = %v", slow.most, concurrentWorkflowRunListings, err)
	}
}

func TestLastRunColumnShowsEachWorkflowItsOwnRunWhetherItCameFromRecentRunsOrItsOwnLookup(t *testing.T) {
	provider := newFakeProvider()
	provider.outsideRecentRuns[latestRunKey(provider.workflows[storefrontRepository][1])] = true

	model := startedModel(t, provider, allWorkflowsSection)

	if line := lineWith(model, "Checks"); !strings.Contains(line, RunStatusFailed.mark()) {
		t.Fatalf("the row %q should show the run found by its own lookup", line)
	}
	if line := lineWith(model, "Deploy"); !strings.Contains(line, RunStatusRunning.mark()) {
		t.Fatalf("the row %q should show the run from the recent runs", line)
	}
}

func TestLastRunColumnStaysUnloadedForAWorkflowWhoseOwnLookupFails(t *testing.T) {
	provider := newFakeProvider()
	provider.outsideRecentRuns[latestRunKey(provider.workflows[storefrontRepository][1])] = true
	provider.fail("LatestRun", errorForTests)

	model := startedModel(t, provider, allWorkflowsSection)

	if line := lineWith(model, "Checks"); !strings.Contains(line, "…") {
		t.Fatalf("the row %q should show the placeholder", line)
	}
	if line := lineWith(model, "Deploy"); strings.Contains(line, "…") {
		t.Fatalf("the row %q should not wait for another workflow's lookup", line)
	}
}

func TestLastRunColumnStaysUnloadedWhenTheLookupFails(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("LatestRuns", errorForTests)

	model := startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"All\"\nkind = \"workflows\"\n")

	line := lineWith(model, "Checks")
	if !strings.Contains(line, "…") || strings.Contains(line, RunStatusFailed.mark()) {
		t.Fatalf("the row %q should show the placeholder", line)
	}
}

func TestEnterOnARunOpensItsRunScreen(t *testing.T) {
	provider := newFakeProvider()
	newest := provider.runs[storefrontRepository][1]

	model := startedModel(t, provider, "")
	plugintest.Press(t, model, "enter")

	assertShows(t, model, newest.Repository.FullName()+"  "+newest.Workflow, newest.Title, "esc back")
}

func TestEnterOnAWorkflowOpensTheScreenOfItsLatestRun(t *testing.T) {
	provider := newFakeProvider()
	checks := provider.runs[storefrontRepository][0]

	model := startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"All\"\nkind = \"workflows\"\nworkflows = [\"Checks\"]\n")
	plugintest.Press(t, model, "enter")

	assertShows(t, model, checks.Title, "esc back")
}

func TestEnterOnAWorkflowThatNeverRanShowsANoticeAndOpensNoScreen(t *testing.T) {
	provider := newFakeProvider()

	model := startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"Some\"\nkind = \"workflows\"\nworkflows = [\"Release\"]\n")
	plugintest.Press(t, model, "enter")

	assertShows(t, model, "No runs yet")
	assertHides(t, model, "esc back")
}

func TestOpenKeyOnARunOpensItsURLInTheBrowser(t *testing.T) {
	calls := stubOpen(t)
	provider := newFakeProvider()
	newest := provider.runs[storefrontRepository][1]

	model := startedModel(t, provider, "")
	plugintest.Press(t, model, "o")

	if len(*calls) != 1 || (*calls)[0][0] != "open" || (*calls)[0][1] != newest.URL {
		t.Fatalf("commands run = %v", *calls)
	}
}

func TestOpenKeyOnAWorkflowOpensTheWorkflowsPage(t *testing.T) {
	calls := stubOpen(t)
	provider := newFakeProvider()
	deploy := provider.workflows[storefrontRepository][0]

	model := startedModel(t, provider, "\n[[workflows.sections]]\ntitle = \"Some\"\nkind = \"workflows\"\nworkflows = [\"Deploy\"]\n")
	plugintest.Press(t, model, "o")

	if len(*calls) != 1 || (*calls)[0][1] != deploy.URL {
		t.Fatalf("commands run = %v", *calls)
	}
}

func TestFacetsOfARunsSectionNarrowByRepositoryAndByWorkflow(t *testing.T) {
	model := startedModel(t, newFakeProvider(), "")

	plugintest.Press(t, model, "f")

	assertShows(t, model, "Repository", "acme/storefront", "acme/billing", "Workflow", "Deploy", "Checks", "Nightly")
}

const mergeQueueSection = "\n[[workflows.sections]]\ntitle = \"Merge queue\"\nkind = \"merge_queue\"\n"

func TestMergeQueueSectionCombinesRepositoriesInConfiguredOrderThenByPosition(t *testing.T) {
	provider := newFakeProvider()
	storefront := provider.queues[storefrontRepository]
	billing := provider.queues[billingRepository]
	firstInStorefront, secondInStorefront := storefront[1], storefront[0]

	model := startedModel(t, provider, mergeQueueSection)

	positions := order(model, firstInStorefront.Title, secondInStorefront.Title, billing[0].Title)
	if !slices.IsSorted(positions) || positions[0] < 0 {
		t.Fatalf("titles appear at %v, expected storefront 1, storefront 2, then billing:%s", positions, describe(model))
	}
}

func TestMergeQueueSectionShowsEachColumnOfAnEntry(t *testing.T) {
	provider := newFakeProvider()
	entry := provider.queues[storefrontRepository][1]
	withoutEstimate := provider.queues[billingRepository][0]

	model := startedModel(t, provider, mergeQueueSection)

	line := lineWith(model, entry.Title)
	for _, expected := range []string{
		RunStatusSucceeded.mark(), entry.Repository.Name, "#" + strconv.Itoa(entry.Number), QueueStateMergeable.word(), "12m",
		"~" + durationText(entry.EstimatedTimeToMerge), entry.Author,
	} {
		if !strings.Contains(line, expected) {
			t.Fatalf("the row %q does not show %q", line, expected)
		}
	}
	if line := lineWith(model, withoutEstimate.Title); strings.Contains(line, "~") {
		t.Fatalf("the row %q shows an estimate", line)
	}
}

func TestMergeQueueSectionFailsToLoadWhenAnyRepositoryFails(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("MergeQueue", errorForTests)

	model := startedModel(t, provider, mergeQueueSection)

	assertShows(t, model, "provider failed")
	assertHides(t, model, provider.queues[billingRepository][0].Title)
}

func TestOpenKeyOnAQueuedPullRequestOpensItsURLInTheBrowser(t *testing.T) {
	calls := stubOpen(t)
	provider := newFakeProvider()
	front := provider.queues[storefrontRepository][1]

	model := startedModel(t, provider, mergeQueueSection)
	plugintest.Press(t, model, "o")

	if len(*calls) != 1 || (*calls)[0][0] != "open" || (*calls)[0][1] != front.URL {
		t.Fatalf("commands run = %v", *calls)
	}
}

type heldLatestRuns struct {
	Provider
	release chan struct{}
}

func (held *heldLatestRuns) LatestRun(workflow Workflow) (Run, bool, error) {
	<-held.release
	return held.Provider.LatestRun(workflow)
}

func TestLastRunColumnDeliversTheWorkflowsOfRecentRunsWithoutWaitingForTheOthersLookups(t *testing.T) {
	fake := newFakeProvider()
	checks := fake.workflows[storefrontRepository][1]
	deploy := fake.workflows[storefrontRepository][0]
	fake.outsideRecentRuns[latestRunKey(checks)] = true
	held := &heldLatestRuns{Provider: fake, release: make(chan struct{})}
	rows := []plugin.Row{WorkflowRow{Workflow: deploy}, WorkflowRow{Workflow: checks}}
	board := workflowsBoard(held, section{title: "All", repositories: []Repository{storefrontRepository}})
	fetches := board.Columns[3].Load(rows)

	if len(fetches) != 2 {
		t.Fatalf("the column made %d fetches, expected the recent runs and the lookups", len(fetches))
	}
	fromRecentRuns, err := fetches[0]()

	if err != nil {
		t.Fatal(err)
	}
	if _, delivered := fromRecentRuns[WorkflowRow{Workflow: deploy}.Key()]; !delivered || len(fromRecentRuns) != 1 {
		t.Fatalf("the first fetch delivered %v, expected only the deploy workflow", fromRecentRuns)
	}
	close(held.release)
	fromLookups, err := fetches[1]()
	if err != nil {
		t.Fatal(err)
	}
	if _, delivered := fromLookups[WorkflowRow{Workflow: checks}.Key()]; !delivered || len(fromLookups) != 1 {
		t.Fatalf("the second fetch delivered %v, expected only the checks workflow", fromLookups)
	}
	if lookups := fake.recentRunRepositories(); len(lookups) != 1 {
		t.Fatalf("recent runs were asked for %d times by the two fetches, expected once", len(lookups))
	}
}

func TestRunsSectionFailsToLoadWhenTheWorkflowsOfARepositoryCannotBeListed(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("Workflows", errorForTests)
	configured := section{title: "Some", workflows: []string{"Deploy"}, repositories: []Repository{storefrontRepository}, limit: defaultLimit}

	rows, err := loadRuns(provider, configured)

	if err != errorForTests || rows != nil {
		t.Fatalf("rows = %v, error = %v", rows, err)
	}
}

func TestWorkflowRowsAreKeyedByRepositoryAndFile(t *testing.T) {
	workflow := newFakeProvider().workflows[billingRepository][1]

	if key := (WorkflowRow{Workflow: workflow}).Key(); key != "acme/billing/release.yaml" {
		t.Fatalf("key = %q", key)
	}
}

func TestMergeQueueRowsAreKeyedByThePullRequestsURL(t *testing.T) {
	entry := newFakeProvider().queues[billingRepository][0]

	if key := (QueueRow{Entry: entry}).Key(); key != entry.URL {
		t.Fatalf("key = %q, expected %q", key, entry.URL)
	}
}

func TestFacetOfAMergeQueueSectionNarrowsByRepository(t *testing.T) {
	model := startedModel(t, newFakeProvider(), mergeQueueSection)

	plugintest.Press(t, model, "f")

	assertShows(t, model, "Repository", "acme/storefront", "acme/billing")
}
