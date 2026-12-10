package pullrequests

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// polledTimeline is a started board whose timeline has been polled once, which is the baseline,
// with a recorder of the events that later polls report.
func polledTimeline(t *testing.T, provider *fakeProvider) (*plugin.Model, *plugin.Host, *eventRecorder) {
	t.Helper()
	recorder := &eventRecorder{}
	host, err := newSetup(provider).alongside(recorder).host(t)
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Start(t, model)
	plugintest.Settle(t, model, host.PollFeed(BoardName))
	return model, host, recorder
}

// reported drains the events the recorder has seen.
func (recorder *eventRecorder) reported() []plugin.Event {
	var events []plugin.Event
	for {
		select {
		case event := <-recorder.events:
			events = append(events, event)
		default:
			return events
		}
	}
}

func TestTimelineReportsWhatHappenedAfterTheFirstPollWithWhoDidItAndNothingBefore(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(1)
	provider.addToTimeline(pr, TimelineItem{ID: "before", Kind: TimelineComment, Actor: "early"})
	model, host, recorder := polledTimeline(t, provider)
	items := []TimelineItem{
		{ID: "comment", Kind: TimelineComment, Actor: "alice"},
		{ID: "approval", Kind: TimelineReview, Review: ReviewStateApproved, Actor: "bob"},
		{ID: "changes", Kind: TimelineReview, Review: ReviewStateChangesRequested, Actor: "bob"},
		{ID: "review", Kind: TimelineReview, Review: ReviewStateCommented, Actor: "bob"},
		{ID: "diff", Kind: TimelineDiffComment, Actor: "bob"},
		{ID: "reply", Kind: TimelineDiffReply, Actor: "bob"},
		{ID: "ready", Kind: TimelineReadyForReview, Actor: "person"},
		{ID: "draft", Kind: TimelineConvertedToDraft, Actor: "person"},
		{ID: "requested", Kind: TimelineReviewRequested, Actor: "person", Subject: "carol"},
		{ID: "enabled", Kind: TimelineAutoMergeEnabled, Actor: "person"},
		{ID: "disabled", Kind: TimelineAutoMergeDisabled, Actor: "person"},
	}
	for _, item := range items {
		provider.addToTimeline(pr, item)
	}

	plugintest.Settle(t, model, host.PollFeed(BoardName))

	expected := []struct{ id, kind, summary string }{
		{"comment", EventCommented, "alice commented"},
		{"approval", EventReviewed, "bob approved"},
		{"changes", EventReviewed, "bob requested changes"},
		{"review", EventReviewed, "bob reviewed"},
		{"diff", EventCommented, "bob commented on the diff"},
		{"reply", EventCommented, "bob replied on the diff"},
		{"ready", EventReadyForReview, "person marked it ready for review"},
		{"draft", EventConvertedToDraft, "person converted it to a draft"},
		{"requested", EventReviewRequested, "person requested a review from carol"},
		{"enabled", EventAutoMergeEnabled, "person enabled auto-merge"},
		{"disabled", EventAutoMergeDisabled, "person disabled auto-merge"},
	}
	events := recorder.reported()
	if len(events) != len(expected) {
		t.Fatalf("events = %+v", events)
	}
	for index, want := range expected {
		got := events[index]
		if got.ID != want.id || got.Kind != want.kind || got.Summary != pr.Label()+": "+want.summary || got.Actor != items[index].Actor {
			t.Errorf("event %d = %+v, expected %+v", index, got, want)
		}
		if got.Board != BoardName || got.RowKey != (Row{PullRequest: pr}).Key() {
			t.Errorf("event %d is about %q on %q", index, got.RowKey, got.Board)
		}
	}
}

func TestTimelineLeavesOutWhatBotsDid(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(1)
	model, host, recorder := polledTimeline(t, provider)
	provider.addToTimeline(pr, TimelineItem{ID: "bot", Kind: TimelineComment, Actor: "renovate", ActorIsBot: true})
	provider.addToTimeline(pr, TimelineItem{ID: "person", Kind: TimelineComment, Actor: "alice"})

	plugintest.Settle(t, model, host.PollFeed(BoardName))

	events := recorder.reported()
	if len(events) != 1 || events[0].ID != "person" {
		t.Fatalf("events = %+v", events)
	}
}

func TestTimelineReportsNothingWhenARepositoryCannotBeListed(t *testing.T) {
	provider := newFakeProvider()
	model, host, recorder := polledTimeline(t, provider)
	provider.addToTimeline(provider.pullRequest(1), TimelineItem{ID: "comment", Kind: TimelineComment, Actor: "alice"})
	provider.fail("Timeline", errorForTests)

	plugintest.Settle(t, model, host.PollFeed(BoardName))

	if events := recorder.reported(); len(events) != 0 {
		t.Fatalf("events = %+v", events)
	}
}

func TestActionsWhoseResultShowsInTheTimelinePollItOnceTheyHaveSucceeded(t *testing.T) {
	tests := map[string]struct {
		failure  error
		expected func(provider *fakeProvider) int
	}{
		"succeeds": {nil, func(provider *fakeProvider) int { return len(provider.repositories) }},
		"fails":    {errorForTests, func(*fakeProvider) int { return 0 }},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			provider := newFakeProvider()
			provider.fail("SetDraft", test.failure)
			model := loadedBoardWith(t, provider)
			if provider.timelinePolls() != 0 {
				t.Fatalf("the timeline was polled before the action")
			}

			press(t, model, "d")

			if got, expected := provider.timelinePolls(), test.expected(provider); got != expected {
				t.Fatalf("timeline polls = %d, expected %d", got, expected)
			}
		})
	}
}

func TestTimelineReportsAReviewRequestWithoutWhoWasAskedWithoutDanglingFrom(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(1)
	model, host, recorder := polledTimeline(t, provider)
	provider.addToTimeline(pr, TimelineItem{ID: "request", Kind: TimelineReviewRequested, Actor: "person"})

	plugintest.Settle(t, model, host.PollFeed(BoardName))

	events := recorder.reported()
	if len(events) != 1 || events[0].Summary != pr.Label()+": person requested a review" {
		t.Fatalf("events = %+v", events)
	}
}

func TestTimelineStillReportsTheRepositoriesThatCanBeListedAndNamesTheOneThatCannot(t *testing.T) {
	provider := newFakeProvider()
	model, host, recorder := polledTimeline(t, provider)
	provider.addToTimeline(PullRequest{Repository: reportsRepository, Number: 7}, TimelineItem{ID: "reports-comment", Kind: TimelineComment, Actor: "alice"})
	provider.addToTimeline(PullRequest{Repository: billingRepository, Number: 3}, TimelineItem{ID: "billing-comment", Kind: TimelineComment, Actor: "alice"})
	provider.addToTimeline(PullRequest{Repository: storefrontRepository, Number: 1}, TimelineItem{ID: "storefront-comment", Kind: TimelineComment, Actor: "alice"})
	provider.fail("Timeline "+billingRepository.FullName(), errorForTests)

	plugintest.Settle(t, model, host.PollFeed(BoardName))

	var ids []string
	for _, event := range recorder.reported() {
		ids = append(ids, event.ID)
	}
	if expected := []string{"storefront-comment", "reports-comment"}; !slices.Equal(ids, expected) {
		t.Fatalf("events = %v, expected %v in the order of the repositories", ids, expected)
	}
	if expected := "Events failed: " + billingRepository.FullName(); !strings.Contains(ansi.Strip(model.View()), expected) {
		t.Fatalf("screen does not show %q", expected)
	}
}
