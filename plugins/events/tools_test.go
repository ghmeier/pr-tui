package events

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// searchClient serves the tools of a host whose database holds the events.
func searchClient(t *testing.T, events ...plugin.Event) *plugintest.ToolClient {
	t.Helper()
	path := databasePathIn(t)
	if err := openedStore(t, path).record(events); err != nil {
		t.Fatal(err)
	}
	text := configurationText(t, path, "") + fmt.Sprintf("[mcp]\naddress = %q\n", plugintest.FreeAddress(t))
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), []plugin.Plugin{&reporter{}, &eventsPlugin{}})
	if err != nil {
		t.Fatal(err)
	}
	return plugintest.ServeTools(t, host.ToolServerURL(), host.Model())
}

// summariesFound calls search_events and returns the summaries of the events it returns.
func summariesFound(t *testing.T, client *plugintest.ToolClient, arguments map[string]any) []string {
	t.Helper()
	text, failed := client.Call(t, "search_events", arguments)
	var found []foundEvent
	if err := json.Unmarshal([]byte(text), &found); failed || err != nil {
		t.Fatalf("search_events = %q, failed = %v, err = %v", text, failed, err)
	}
	summaries := make([]string, len(found))
	for index, event := range found {
		summaries[index] = event.Summary
	}
	return summaries
}

func TestSearchEventsMatchesEveryWordInAnyCaseAndLeavesOutEventsMissingOne(t *testing.T) {
	both := plugin.Event{Summary: "storefront #12: CI failed", Time: time.Now()}
	onlyOne := plugin.Event{Summary: "storefront #13: CI passed", Time: time.Now()}
	client := searchClient(t, both, onlyOne)

	found := summariesFound(t, client, map[string]any{"query": "STOREFRONT failed"})

	if len(found) != 1 || found[0] != both.Summary {
		t.Fatalf("found = %v, expected only %q", found, both.Summary)
	}
}

func TestSearchEventsLooksInTheDetailAndTakesPercentSignsLiterally(t *testing.T) {
	withDetail := plugin.Event{Summary: "reply", Detail: "coverage dropped to 50% overall", Time: time.Now()}
	other := plugin.Event{Summary: "reply", Detail: "coverage dropped to 50 points", Time: time.Now()}
	client := searchClient(t, withDetail, other)

	found := summariesFound(t, client, map[string]any{"query": "50%"})

	if len(found) != 1 {
		t.Fatalf("found = %v, expected only the event with a percent sign", found)
	}
}

func TestSearchEventsFiltersByBoardAndKind(t *testing.T) {
	wanted := plugin.Event{Board: "pull_requests", Kind: "ci_failed", Summary: "wanted", Time: time.Now()}
	otherBoard := plugin.Event{Board: "workflows", Kind: "ci_failed", Summary: "other board", Time: time.Now()}
	otherKind := plugin.Event{Board: "pull_requests", Kind: "merged", Summary: "other kind", Time: time.Now()}
	client := searchClient(t, wanted, otherBoard, otherKind)

	found := summariesFound(t, client, map[string]any{"board": wanted.Board, "kind": wanted.Kind})

	if len(found) != 1 || found[0] != wanted.Summary {
		t.Fatalf("found = %v, expected only %q", found, wanted.Summary)
	}
}

func TestSearchEventsReturnsOnlyEventsAtOrAfterSince(t *testing.T) {
	start := time.Now().Add(-time.Hour)
	before := plugin.Event{Summary: "before", Time: start.Add(-time.Hour)}
	after := plugin.Event{Summary: "after", Time: start.Add(time.Hour)}
	client := searchClient(t, before, after)

	found := summariesFound(t, client, map[string]any{"since": start.Format(time.RFC3339)})

	if len(found) != 1 || found[0] != after.Summary {
		t.Fatalf("found = %v, expected only %q", found, after.Summary)
	}
}

func TestSearchEventsReturnsTheNewestEventsUpToTheLimit(t *testing.T) {
	start := time.Now()
	var events []plugin.Event
	for number := 1; number <= 5; number++ {
		events = append(events, plugin.Event{Summary: fmt.Sprintf("event %d", number), Time: start.Add(time.Duration(number) * time.Second)})
	}
	client := searchClient(t, events...)

	found := summariesFound(t, client, map[string]any{"limit": 2})

	if len(found) != 2 || found[0] != events[4].Summary || found[1] != events[3].Summary {
		t.Fatalf("found = %v, expected the two newest, newest first", found)
	}
}

func TestSearchEventsRejectsASinceThatIsNotRFC3339NamingTheField(t *testing.T) {
	client := searchClient(t)

	text, failed := client.Call(t, "search_events", map[string]any{"since": "yesterday"})

	if !failed || !strings.Contains(text, "since") {
		t.Fatalf("search_events = %q, failed = %v", text, failed)
	}
}

func TestSearchEventsReturnsWhoDidIt(t *testing.T) {
	recorded := plugin.Event{Kind: "commented", Actor: "reviewer", Summary: "reviewer commented", Time: time.Now()}
	client := searchClient(t, recorded)

	text, failed := client.Call(t, "search_events", map[string]any{})

	var found []foundEvent
	if err := json.Unmarshal([]byte(text), &found); failed || err != nil || len(found) != 1 || found[0].Actor != recorded.Actor {
		t.Fatalf("search_events = %q, failed = %v, err = %v", text, failed, err)
	}
}
