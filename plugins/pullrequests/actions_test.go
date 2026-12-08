package pullrequests

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/shell"
)

func TestOpenRunsOpenWithTheSelectedUrl(t *testing.T) {
	provider := newFakeProvider()
	commands := recordShell(t)

	press(t, loadedBoardWith(t, provider), "down", "o")

	assertCommands(t, commands, []string{"open", provider.pullRequest(3).URL})
}

func TestOpenShowsTheFailureWhenTheBrowserCannotBeOpened(t *testing.T) {
	original := shell.Run
	shell.Run = func(arguments ...string) ([]byte, error) { return nil, errorForTests }
	t.Cleanup(func() { shell.Run = original })

	model := loadedBoard(t)
	press(t, model, "o")

	if !strings.Contains(view(model), "Failed: "+errorForTests.Error()) {
		t.Fatalf("view:\n%s", view(model))
	}
}

func TestDraftKeyMarksDraftReadyWithoutAsking(t *testing.T) {
	provider := newFakeProvider()

	press(t, loadedBoardWith(t, provider), "d")

	assertCalls(t, provider, draftCall(provider.pullRequest(1), false))
}

func TestDraftKeyConvertsReadyBackToDraftWithoutAsking(t *testing.T) {
	provider := newFakeProvider()

	press(t, loadedBoardWith(t, provider), "down", "d")

	assertCalls(t, provider, draftCall(provider.pullRequest(3), true))
}

func TestDraftKeyNamesThePullRequestInItsNoticeWhileItWorks(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	model.Update(keyMessage("d"))

	if notice := view(model); !strings.Contains(notice, provider.pullRequest(1).toggleDraftNotice()) {
		t.Fatalf("view:\n%s", notice)
	}
}

func TestDraftKeyReloadsTheBoardWhenTheProviderAccepts(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)
	provider.pullRequests[0].IsDraft = false
	provider.pullRequests[0].Title = "Now ready"

	press(t, model, "d")

	if !strings.Contains(view(model), "Now ready") {
		t.Fatalf("the board did not reload:\n%s", view(model))
	}
}

func TestDraftKeyShowsTheFailureWhenTheProviderRefuses(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("SetDraft", errorForTests)

	model := loadedBoardWith(t, provider)
	press(t, model, "d")

	if !strings.Contains(view(model), "Failed: "+errorForTests.Error()) {
		t.Fatalf("view:\n%s", view(model))
	}
}

func TestReviewKeyOnADraftMarksItReadyThenRequestsTheTeam(t *testing.T) {
	provider := newFakeProvider()

	press(t, loadedBoardWith(t, provider), "t", "enter")

	draft := provider.pullRequest(1)
	assertCalls(t, provider, draftCall(draft, false), teamReviewCall(draft))
}

func TestReviewKeyOnAReadyPullRequestOnlyRequestsTheTeam(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[2].RequestedTeams = nil

	press(t, loadedBoardWith(t, provider), "down", "t", "enter")

	assertCalls(t, provider, teamReviewCall(provider.pullRequest(3)))
}

func TestReviewKeyDoesNotRequestTheTeamWhenMarkingReadyFails(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("SetDraft", errorForTests)
	model := loadedBoardWith(t, provider)

	press(t, model, "t", "enter")

	assertCalls(t, provider, draftCall(provider.pullRequest(1), false))
	if !strings.Contains(view(model), "Failed: "+errorForTests.Error()) {
		t.Fatalf("view:\n%s", view(model))
	}
}

func TestReviewKeyIsNotRegisteredWithoutAReviewTeam(t *testing.T) {
	provider := newFakeProvider()
	provider.reviewTeam = ""
	model := loadedBoardWith(t, provider)

	press(t, model, "t")

	assertCalls(t, provider)
	if help := helpLine(model); strings.Contains(help, "request") {
		t.Fatalf("help = %q", help)
	}
}

func TestHelpOffersTheReviewKeyWhenATeamIsConfigured(t *testing.T) {
	model := loadedBoard(t)

	help := helpLine(model)

	if !strings.Contains(help, "t request") {
		t.Fatalf("help = %q", help)
	}
}

func TestDraftKeyIsLabelledReadyOnADraftAndDraftOnAReadyPullRequest(t *testing.T) {
	model := loadedBoard(t)

	onDraft := helpLine(model)
	press(t, model, "down")
	onReady := helpLine(model)

	if !strings.Contains(onDraft, "d ready") || strings.Contains(onDraft, "d draft") {
		t.Fatalf("help on the draft = %q", onDraft)
	}
	if !strings.Contains(onReady, "d draft") || strings.Contains(onReady, "d ready") {
		t.Fatalf("help on the ready pull request = %q", onReady)
	}
}

func TestReviewKeyIsLabelledReviewOnTheViewersOwnPullRequestAndOnOthers(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[0].Author = testViewer
	model := loadedBoardWith(t, provider)

	onOwn := helpLine(model)
	press(t, model, "down")
	onOthers := helpLine(model)

	for name, help := range map[string]string{"own": onOwn, "others": onOthers} {
		if !strings.Contains(help, "a review") || strings.Contains(help, "a comment") {
			t.Fatalf("help on %s pull request = %q", name, help)
		}
	}
}

func TestHelpListsTheActionsInTheOrderOfTheBoardAndNamesTheConfiguredEditor(t *testing.T) {
	model := loadedBoard(t)
	plugintest.Resize(t, model, 200, 30)

	help := helpLine(model)

	expected := "enter diff · p description · o open · v " + testEditorName + " · d ready · t request" +
		" · m merge · a review · f filters · r refresh · q quit"
	if help != expected {
		t.Fatalf("help = %q, expected %q", help, expected)
	}
}

func TestMergeKeyOffersMergingNowOrEnablingAutoMergeWhenAutoMergeIsOff(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	press(t, model, "m")

	asked := view(model)
	for _, expected := range []string{"Merge " + provider.pullRequest(1).label(), mergeNowOption, enableAutoMergeOption} {
		if !strings.Contains(asked, expected) {
			t.Fatalf("view should contain %q:\n%s", expected, asked)
		}
	}
	if strings.Contains(asked, disableAutoMergeOption) {
		t.Fatalf("view offers disabling auto-merge that is off:\n%s", asked)
	}
	assertCalls(t, provider)
}

func TestMergeKeyOffersDisablingAutoMergeWhenAutoMergeIsOn(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	press(t, model, "down", "m")

	asked := view(model)
	if !strings.Contains(asked, mergeNowOption) || !strings.Contains(asked, disableAutoMergeOption) {
		t.Fatalf("view:\n%s", asked)
	}
	if strings.Contains(asked, enableAutoMergeOption) {
		t.Fatalf("view offers enabling auto-merge that is on:\n%s", asked)
	}
}

func TestChoosingToEnableAutoMergeOnADraftMarksItReadyThenEnablesItWithoutAsking(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)
	draft := provider.pullRequest(1)

	press(t, model, "m", "2")

	assertCalls(t, provider, draftCall(draft, false), autoMergeCall(draft, true))
}

func TestChoosingToDisableAutoMergeDisablesItWithoutAsking(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)
	selected := provider.pullRequest(3)

	press(t, model, "down", "m", "2")

	assertCalls(t, provider, autoMergeCall(selected, false))
}

func TestChoosingToMergeNowAsksBeforeMerging(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)
	selected := provider.pullRequest(3)

	press(t, model, "down", "m", "1")
	asked := view(model)
	callsWhileAsking := provider.recorded()
	press(t, model, "y")

	if !strings.Contains(asked, "Merge "+selected.label()+" now (squash)?") || len(callsWhileAsking) != 0 {
		t.Fatalf("view while asking:\n%s\ncalls = %v", asked, callsWhileAsking)
	}
	assertCalls(t, provider, mergeCall(selected))
}

func TestChoosingToMergeNowOnADraftSaysItIsMarkedReadyThenMarksItReadyAndMerges(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)
	draft := provider.pullRequest(1)

	press(t, model, "m", "1")
	asked := view(model)
	press(t, model, "y")

	if !strings.Contains(asked, "now (squash)? It will be marked ready first.") {
		t.Fatalf("view while asking:\n%s", asked)
	}
	assertCalls(t, provider, draftCall(draft, false), mergeCall(draft))
}

func TestMergingADraftNowDoesNotMergeWhenMarkingItReadyFails(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("SetDraft", errorForTests)
	model := loadedBoardWith(t, provider)

	press(t, model, "m", "1", "y")

	assertCalls(t, provider, draftCall(provider.pullRequest(1), false))
	if !strings.Contains(view(model), "Failed: "+errorForTests.Error()) {
		t.Fatalf("view:\n%s", view(model))
	}
}

func TestDecliningTheMergeConfirmationMergesNothing(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	press(t, model, "m", "1", "n")

	assertCalls(t, provider)
	if strings.Contains(view(model), "now (squash)?") {
		t.Fatalf("the question is still shown:\n%s", view(model))
	}
}

func TestReviewKeyIsNoLongerBoundToE(t *testing.T) {
	provider := newFakeProvider()

	press(t, loadedBoardWith(t, provider), "e")

	assertCalls(t, provider)
}

func TestEditorKeyOpensTheWorktreeAndTheProvidersChangedFiles(t *testing.T) {
	provider := newFakeProvider()
	commands := recordShell(t)
	model := loadedBoardWith(t, provider)

	press(t, model, "down", "v")

	assertCommands(t, commands, append([]string{
		"wt", "-C", filepath.Join(testCloneRoot, provider.pullRequest(3).Repository.Name), "switch", "pr:3",
		"--no-cd", "-x", testEditorCommand[0], "--", testEditorCommand[1], ".",
	}, provider.changedFiles...))
	if strings.Contains(view(model), "Opening") {
		t.Fatalf("the notice should be gone once the editor opened:\n%s", view(model))
	}
}

func TestEditorKeyNamesTheEditorInItsNoticeWhileItWorks(t *testing.T) {
	provider := newFakeProvider()
	recordShell(t)
	model := loadedBoardWith(t, provider)

	model.Update(keyMessage("v"))

	expected := "Opening " + provider.pullRequest(1).label() + " in " + testEditorName + "…"
	if !strings.Contains(view(model), expected) {
		t.Fatalf("view:\n%s", view(model))
	}
}

func TestEditorKeyStillOpensTheWorktreeWhenTheChangedFilesCannotBeListed(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("ChangedFiles", errorForTests)
	commands := recordShell(t)

	press(t, loadedBoardWith(t, provider), "down", "v")

	assertCommands(t, commands, []string{
		"wt", "-C", filepath.Join(testCloneRoot, provider.pullRequest(3).Repository.Name), "switch", "pr:3",
		"--no-cd", "-x", testEditorCommand[0], "--", testEditorCommand[1], ".",
	})
}

func TestEditorKeyPassesAStringCommandAsTheOnlyProgramWordEvenWithSpaces(t *testing.T) {
	provider := newFakeProvider()
	commands := recordShell(t)
	program := "/Applications/Some Editor.app/Contents/bin/edit"

	press(t, newSetup(provider).withEditorCommand(program).started(t), "down", "v")

	assertCommands(t, commands, append([]string{
		"wt", "-C", filepath.Join(testCloneRoot, provider.pullRequest(3).Repository.Name), "switch", "pr:3",
		"--no-cd", "-x", program, "--", ".",
	}, provider.changedFiles...))
}

func TestEditorKeyExplainsWhenWorktrunkIsNotInstalled(t *testing.T) {
	failShell(t, &exec.Error{Name: "wt", Err: exec.ErrNotFound})
	model := loadedBoard(t)

	press(t, model, "v")

	if !strings.Contains(view(model), "Failed: "+errWorktrunkMissing.Error()) {
		t.Fatalf("view:\n%s", view(model))
	}
}

func TestEditorKeyShowsTheFailureWhenTheWorktreeCannotBeOpened(t *testing.T) {
	failShell(t, errorForTests)
	model := loadedBoard(t)

	press(t, model, "v")

	if !strings.Contains(view(model), "Failed: "+errorForTests.Error()) {
		t.Fatalf("view:\n%s", view(model))
	}
}

// rowRefreshingActions are the keys of each action that changes one pull request, which the
// board answers by reloading that pull request alone.
var rowRefreshingActions = map[string][]string{
	"draft":             {"d"},
	"request review":    {"t", "enter"},
	"review":            {"a", "1", "y"},
	"merge now":         {"m", "1", "y"},
	"enable auto-merge": {"m", "2"},
}

func TestActionsReloadOnlyTheChangedPullRequest(t *testing.T) {
	for name, keys := range rowRefreshingActions {
		t.Run(name, func(t *testing.T) {
			editorWrites(t, "")
			provider := newFakeProvider()
			model := loadedBoardWith(t, provider)
			selected := provider.pullRequest(1)
			listingsBefore, _ := provider.loads()

			press(t, model, keys...)

			listings, reloaded := provider.loads()
			if listings != listingsBefore {
				t.Fatalf("every pull request was loaded %d more times", listings-listingsBefore)
			}
			// A pull request that the action merged is looked up once more, to say how it left the board.
			if expected := []string{selected.URL}; !slices.Equal(slices.Compact(reloaded), expected) {
				t.Fatalf("reloaded %v, expected %v", reloaded, expected)
			}
		})
	}
}

func TestActionThatFailsReloadsNothing(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("SubmitReview", errorForTests)
	editorWrites(t, "")
	model := loadedBoardWith(t, provider)
	listingsBefore, _ := provider.loads()

	press(t, model, "a", "1", "y")

	listings, reloaded := provider.loads()
	if listings != listingsBefore || len(reloaded) != 0 {
		t.Fatalf("loaded every pull request %d more times and reloaded %v", listings-listingsBefore, reloaded)
	}
}

func TestMergedPullRequestDisappearsFromTheBoard(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)
	merged, others := provider.pullRequest(1), []PullRequest{provider.pullRequest(3)}

	press(t, model, "m", "1", "y")

	if strings.Contains(view(model), merged.Title) {
		t.Fatalf("the merged pull request is still listed:\n%s", view(model))
	}
	for _, other := range others {
		if !strings.Contains(view(model), other.Title) {
			t.Fatalf("%q is no longer listed:\n%s", other.Title, view(model))
		}
	}
}

func TestPullRequestThatStaysOpenAfterAnActionStaysOnTheBoard(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	press(t, model, "m", "2")

	assertShown(t, model, provider, provider.pullRequest(1), provider.pullRequest(3))
}

func TestReloadedPullRequestShowsItsNewState(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)
	provider.pullRequests[0].Title = "Retitled"

	press(t, model, "d")

	if !strings.Contains(view(model), provider.pullRequests[0].Title) {
		t.Fatalf("the row was not reloaded:\n%s", view(model))
	}
}

func TestReloadFailureShowsTheErrorAndKeepsTheRow(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("PullRequest", errorForTests)
	model := loadedBoardWith(t, provider)

	press(t, model, "d")

	if !strings.Contains(view(model), "Refresh failed: "+errorForTests.Error()) {
		t.Fatalf("view:\n%s", view(model))
	}
	assertShown(t, model, provider, provider.pullRequest(1), provider.pullRequest(3))
}
