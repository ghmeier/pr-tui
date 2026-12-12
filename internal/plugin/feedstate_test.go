package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

var restartTime = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)

// useStateDirectory points the host at a directory the test owns and returns it.
func useStateDirectory(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	useStateDirectoryAt(t, directory)
	return directory
}

// useStateDirectoryAt points the host at the given directory for the rest of the test.
func useStateDirectoryAt(t *testing.T, directory string) {
	t.Helper()
	previous := stateDirectory
	stateDirectory = func() (string, error) { return directory, nil }
	t.Cleanup(func() { stateDirectory = previous })
}

// testConfigurationPath is the path the host of a test was built with.
const testConfigurationPath = "config.toml"

// feedStatePath is where the host saves the feeds of the configuration file at the given path.
func feedStatePath(directory string) string {
	return feedStatePathFor(directory, testConfigurationPath)
}

func feedStatePathFor(directory, configurationPath string) string {
	return filepath.Join(directory, stateFileName("feeds", configurationPath))
}

func writeFeedState(t *testing.T, directory string, records map[string]feedRecord) {
	t.Helper()
	writeFeedStateFor(t, feedStatePath(directory), records)
}

func writeFeedStateFor(t *testing.T, path string, records map[string]feedRecord) {
	t.Helper()
	text, err := json.Marshal(feedStateDocument{Feeds: records})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, text, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFeedState(t *testing.T, directory string) map[string]feedRecord {
	t.Helper()
	return readFeedStateFor(t, feedStatePath(directory))
}

func readFeedStateFor(t *testing.T, path string) map[string]feedRecord {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document feedStateDocument
	if err := json.Unmarshal(text, &document); err != nil {
		t.Fatal(err)
	}
	return document.Feeds
}

// persistentFeedModel is a feedModel that, like the interactive program, reads and writes the
// state directory.
func persistentFeedModel(t *testing.T, source *feedSource) (*Model, *Host, *eventRecorder) {
	t.Helper()
	return persistentFeedModelFor(t, testConfigurationPath, source)
}

func persistentFeedModelFor(t *testing.T, configurationPath string, source *feedSource) (*Model, *Host, *eventRecorder) {
	t.Helper()
	recorder := &eventRecorder{}
	var host *Host
	built, err := buildHostAt(t, configurationPath, `plugins = ["fake"]`+"\n", feedPlugin(source, recorder, &host))
	if err != nil {
		t.Fatal(err)
	}
	model, err := built.InteractiveModel()
	if err != nil {
		t.Fatal(err)
	}
	plugintest.Start(t, model)
	return model, host, recorder
}

// restartedFeedModel is a feed model built after the saved records were written, with the clock
// at restartTime.
func restartedFeedModel(t *testing.T, source *feedSource, records map[string]feedRecord) (*Model, *Host, *eventRecorder) {
	t.Helper()
	directory := useStateDirectory(t)
	writeFeedState(t, directory, records)
	model, host, recorder := persistentFeedModel(t, source)
	model.now = func() time.Time { return restartTime }
	return model, host, recorder
}

func timedEvent(id string, at time.Time) Event {
	event := commentEvent(id)
	event.Time = at
	return event
}

func TestFeedDeliversAnEventListedWhileClosedAndDatedAfterTheSavedPoll(t *testing.T) {
	savedPoll := restartTime.Add(-3 * time.Hour)
	missed := timedEvent("missed", savedPoll.Add(time.Hour))
	source := &feedSource{events: []Event{missed}}
	model, host, recorder := restartedFeedModel(t, source, map[string]feedRecord{"comments": {LastPollStart: savedPoll}})

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); !slices.Equal(got, []string{missed.ID}) {
		t.Fatalf("delivered = %v, expected %q", got, missed.ID)
	}
}

func TestFeedDoesNotDeliverAgainAnEventItSavedAsSeen(t *testing.T) {
	savedPoll := restartTime.Add(-3 * time.Hour)
	seen := timedEvent("seen", savedPoll.Add(time.Hour))
	source := &feedSource{events: []Event{seen}}
	model, host, recorder := restartedFeedModel(t, source, map[string]feedRecord{"comments": {LastPollStart: savedPoll, Seen: []string{seen.ID}}})

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); len(got) != 0 {
		t.Fatalf("delivered = %v", got)
	}
}

func TestFeedDoesNotDeliverAnEventOlderThanADayAfterARestart(t *testing.T) {
	savedPoll := restartTime.Add(-72 * time.Hour)
	tooOld := timedEvent("too-old", restartTime.Add(-25*time.Hour))
	recent := timedEvent("recent", restartTime.Add(-23*time.Hour))
	source := &feedSource{events: []Event{tooOld, recent}}
	model, host, recorder := restartedFeedModel(t, source, map[string]feedRecord{"comments": {LastPollStart: savedPoll}})

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); !slices.Equal(got, []string{recent.ID}) {
		t.Fatalf("delivered = %v, expected only %q", got, recent.ID)
	}
}

func TestFeedDoesNotDeliverAnEventDatedBeforeTheSavedPollAfterARestart(t *testing.T) {
	savedPoll := restartTime.Add(-3 * time.Hour)
	earlier := timedEvent("earlier", savedPoll.Add(-time.Hour))
	source := &feedSource{events: []Event{earlier}}
	model, host, recorder := restartedFeedModel(t, source, map[string]feedRecord{"comments": {LastPollStart: savedPoll}})

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); len(got) != 0 {
		t.Fatalf("delivered = %v", got)
	}
}

func TestFeedRecordsAnEventWithoutATimeAfterARestartAndNeverDeliversIt(t *testing.T) {
	undated := commentEvent("undated")
	source := &feedSource{events: []Event{undated}}
	model, host, recorder := restartedFeedModel(t, source, map[string]feedRecord{"comments": {LastPollStart: restartTime.Add(-time.Hour)}})

	plugintest.Settle(t, model, host.PollFeed("comments"))
	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); len(got) != 0 {
		t.Fatalf("delivered = %v", got)
	}
}

func TestFeedWithoutARecordDeliversNothingOnItsFirstPollEvenWhenOtherFeedsHaveOne(t *testing.T) {
	savedPoll := restartTime.Add(-3 * time.Hour)
	source := &feedSource{events: []Event{timedEvent("listed", savedPoll.Add(time.Hour))}}
	model, host, recorder := restartedFeedModel(t, source, map[string]feedRecord{"other": {LastPollStart: savedPoll}})

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); len(got) != 0 {
		t.Fatalf("delivered = %v", got)
	}
}

func TestFeedWithAMalformedStateFileBaselinesAsWithoutARecord(t *testing.T) {
	directory := useStateDirectory(t)
	if err := os.WriteFile(feedStatePath(directory), []byte(`{"feeds": {"comments": `), 0o644); err != nil {
		t.Fatal(err)
	}
	source := &feedSource{events: []Event{timedEvent("listed", restartTime)}}
	model, host, recorder := persistentFeedModel(t, source)
	model.now = func() time.Time { return restartTime }

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); len(got) != 0 {
		t.Fatalf("delivered = %v", got)
	}
}

func TestFeedSavesWhatItSawAndTheStartOfThePoll(t *testing.T) {
	directory := useStateDirectory(t)
	source := &feedSource{events: []Event{commentEvent("first"), commentEvent("second")}}
	model, host, _ := persistentFeedModel(t, source)
	model.now = func() time.Time { return restartTime }

	plugintest.Settle(t, model, host.PollFeed("comments"))

	record := readFeedState(t, directory)["comments"]
	if !record.LastPollStart.Equal(restartTime) || !slices.Equal(record.Seen, []string{"first", "second"}) {
		t.Fatalf("record = %+v", record)
	}
}

func TestFeedSavesAnEventDeliveredByALaterPollSoARestartDoesNotDeliverItAgain(t *testing.T) {
	directory := useStateDirectory(t)
	source := &feedSource{}
	model, host, _ := persistentFeedModel(t, source)
	model.now = func() time.Time { return restartTime }
	plugintest.Settle(t, model, host.PollFeed("comments"))
	delivered := timedEvent("delivered", restartTime.Add(time.Minute))
	source.set(delivered)
	plugintest.Settle(t, model, host.PollFeed("comments"))

	restarted, restartedHost, recorder := persistentFeedModel(t, &feedSource{events: []Event{delivered}})
	restarted.now = func() time.Time { return restartTime.Add(time.Hour) }
	plugintest.Settle(t, restarted, restartedHost.PollFeed("comments"))

	if saved := readFeedState(t, directory)["comments"]; !slices.Contains(saved.Seen, delivered.ID) {
		t.Fatalf("saved = %+v", saved)
	}
	if got := deliveredIDs(recorder); len(got) != 0 {
		t.Fatalf("delivered after the restart = %v", got)
	}
}

func TestFeedDoesNotWriteAfterAPollThatChangedNothing(t *testing.T) {
	directory := useStateDirectory(t)
	source := &feedSource{events: []Event{commentEvent("first")}}
	model, host, _ := persistentFeedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	if err := os.Remove(feedStatePath(directory)); err != nil {
		t.Fatal(err)
	}

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if _, err := os.Stat(feedStatePath(directory)); !os.IsNotExist(err) {
		t.Fatalf("stat error = %v, expected the file to stay missing", err)
	}
}

func TestFeedDoesNotWriteAfterAFailedPoll(t *testing.T) {
	directory := useStateDirectory(t)
	source := &feedSource{}
	source.fail(os.ErrDeadlineExceeded)
	model, host, _ := persistentFeedModel(t, source)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if _, err := os.Stat(feedStatePath(directory)); !os.IsNotExist(err) {
		t.Fatalf("stat error = %v, expected no file", err)
	}
}

func TestFeedKeepsWorkingWhenTheStateFileCannotBeWritten(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "blocked"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	useStateDirectoryAt(t, filepath.Join(directory, "blocked", "prs"))
	first, added := commentEvent("first"), commentEvent("added")
	source := &feedSource{events: []Event{first}}
	model, host, recorder := persistentFeedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set(first, added)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); !slices.Equal(got, []string{added.ID}) {
		t.Fatalf("delivered = %v, expected %q", got, added.ID)
	}
}

func TestPrintOnceNeitherReadsNorWritesTheFeedState(t *testing.T) {
	previous := stateDirectory
	t.Cleanup(func() { stateDirectory = previous })
	stateDirectory = func() (string, error) {
		t.Error("PrintOnce asked for the state directory")
		return t.TempDir(), nil
	}
	source := &feedSource{}

	_, err := printOnce(t, 100, fakePlugin{name: "fake", setup: func(host *Host) error {
		host.AddBoard(groceryBoard(newRowSource(groceries()...)))
		host.AddFeed(Feed{Name: "comments", Poll: source.poll})
		return nil
	}})

	if err != nil {
		t.Fatal(err)
	}
}

func TestFeedKeepsCatchingUpAfterAPollThatListedEventsWithAnError(t *testing.T) {
	savedPoll := restartTime.Add(-3 * time.Hour)
	fromHealthyRepository := timedEvent("healthy", savedPoll.Add(time.Hour))
	fromFailedRepository := timedEvent("failed", savedPoll.Add(2*time.Hour))
	source := &feedSource{events: []Event{fromHealthyRepository}}
	source.fail(os.ErrDeadlineExceeded)
	model, host, recorder := restartedFeedModel(t, source, map[string]feedRecord{"comments": {LastPollStart: savedPoll}})
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.fail(nil)
	source.set(fromHealthyRepository, fromFailedRepository)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); !slices.Equal(got, []string{fromHealthyRepository.ID, fromFailedRepository.ID}) {
		t.Fatalf("delivered = %v, expected each event once", got)
	}
}

func TestFeedsOfTwoConfigurationFilesKeepSeparateRecords(t *testing.T) {
	directory := useStateDirectory(t)
	firstPath, secondPath := "first/config.toml", "second/config.toml"
	savedPoll := restartTime.Add(-3 * time.Hour)
	firstRecord := feedRecord{LastPollStart: savedPoll, Seen: []string{"first-only"}}
	writeFeedStateFor(t, feedStatePathFor(directory, firstPath), map[string]feedRecord{"comments": firstRecord})
	listed := timedEvent("listed", savedPoll.Add(time.Hour))
	model, host, recorder := persistentFeedModelFor(t, secondPath, &feedSource{events: []Event{listed}})
	model.now = func() time.Time { return restartTime }

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); len(got) != 0 {
		t.Fatalf("the second configuration delivered %v from the first one's record", got)
	}
	if first := readFeedStateFor(t, feedStatePathFor(directory, firstPath))["comments"]; !first.LastPollStart.Equal(savedPoll) || !slices.Equal(first.Seen, firstRecord.Seen) {
		t.Fatalf("first record = %+v, expected %+v", first, firstRecord)
	}
	if second := readFeedStateFor(t, feedStatePathFor(directory, secondPath))["comments"]; !slices.Equal(second.Seen, []string{listed.ID}) {
		t.Fatalf("second record = %+v", second)
	}
}

func TestFeedSavesAnEventDeliveredByAPollWithAnErrorEvenWhenLaterPollsAreQuiet(t *testing.T) {
	savedPoll := restartTime.Add(-3 * time.Hour)
	delivered := timedEvent("delivered", savedPoll.Add(time.Hour))
	source := &feedSource{events: []Event{delivered}}
	source.fail(os.ErrDeadlineExceeded)
	model, host, _ := restartedFeedModel(t, source, map[string]feedRecord{"comments": {LastPollStart: savedPoll}})
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.fail(nil)
	plugintest.Settle(t, model, host.PollFeed("comments"))

	restarted, restartedHost, recorder := persistentFeedModel(t, &feedSource{events: []Event{delivered}})
	restarted.now = func() time.Time { return restartTime.Add(time.Hour) }
	plugintest.Settle(t, restarted, restartedHost.PollFeed("comments"))

	if got := deliveredIDs(recorder); len(got) != 0 {
		t.Fatalf("delivered after the restart = %v", got)
	}
}

func TestFeedKeepsTheStartOfTheLastSuccessfulPollWhenAPollWithAnErrorSavesWhatItSaw(t *testing.T) {
	directory := useStateDirectory(t)
	savedPoll := restartTime.Add(-3 * time.Hour)
	writeFeedState(t, directory, map[string]feedRecord{"comments": {LastPollStart: savedPoll}})
	listed := timedEvent("listed", savedPoll.Add(time.Hour))
	source := &feedSource{events: []Event{listed}}
	source.fail(os.ErrDeadlineExceeded)
	model, host, _ := persistentFeedModel(t, source)
	model.now = func() time.Time { return restartTime }

	plugintest.Settle(t, model, host.PollFeed("comments"))

	record := readFeedState(t, directory)["comments"]
	if !record.LastPollStart.Equal(savedPoll) || !slices.Equal(record.Seen, []string{listed.ID}) {
		t.Fatalf("record = %+v, expected the older start and %q", record, listed.ID)
	}
}

func TestShutdownWritesTheFeedStateThatWasNotWrittenYet(t *testing.T) {
	directory := useStateDirectory(t)
	listed := commentEvent("listed")
	model, _, _ := persistentFeedModel(t, &feedSource{})
	model.now = func() time.Time { return restartTime }
	model.requestPoll(0)
	model.feedPolled(feedPolledMessage{feed: 0, events: []Event{listed}})

	model.Shutdown()

	if record := readFeedState(t, directory)["comments"]; !slices.Equal(record.Seen, []string{listed.ID}) {
		t.Fatalf("record = %+v", record)
	}
}

func TestShutdownDoesNotWriteFeedStateThatIsAlreadyWritten(t *testing.T) {
	directory := useStateDirectory(t)
	model, host, _ := persistentFeedModel(t, &feedSource{events: []Event{commentEvent("listed")}})
	plugintest.Settle(t, model, host.PollFeed("comments"))
	if err := os.Remove(feedStatePath(directory)); err != nil {
		t.Fatal(err)
	}

	model.Shutdown()

	if _, err := os.Stat(feedStatePath(directory)); !os.IsNotExist(err) {
		t.Fatalf("stat error = %v, expected the file to stay missing", err)
	}
}

func TestBurstOfChangesIsWrittenOnceAfterTheDelay(t *testing.T) {
	previous := stateWriteDelay
	stateWriteDelay = 50 * time.Millisecond
	t.Cleanup(func() { stateWriteDelay = previous })
	var writes atomic.Int32
	writer := &stateWriter{write: func() { writes.Add(1) }}
	var finished sync.WaitGroup
	for range 5 {
		command := writer.changed()
		finished.Add(1)
		go func() {
			defer finished.Done()
			command()
		}()
	}

	finished.Wait()

	if writes.Load() != 1 {
		t.Fatalf("writes = %d, expected the burst to be written once", writes.Load())
	}
}
