package github

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/plugins/workflows"
)

const (
	recentRunsEndpoint = "repos/acme/storefront/actions/runs?per_page=50"
	runsEntityTag      = `W/"60e6638f345e7d67"`
)

// runsWithEntityTag is how gh prints a listing with -i: the status line, the headers, an empty line,
// and the body.
var runsWithEntityTag = "HTTP/2.0 200 OK\r\nContent-Type: application/json; charset=utf-8\r\nEtag: " + runsEntityTag + "\r\n\r\n" + runsResponse

// errorOfNotModified is what gh reports when the tag sent is still current: a failure with an
// empty body whose message is the status.
var errorOfNotModified = errors.New("gh: HTTP 304")

// answerWithEntityTagThenFail answers the first request with the listing and the tag, and fails any
// later request that sends the tag.
func answerWithEntityTagThenFail(failure error) func(arguments []string) ([]byte, error) {
	return func(arguments []string) ([]byte, error) {
		if slices.Contains(arguments, "If-None-Match: "+runsEntityTag) {
			return nil, failure
		}
		return []byte(runsWithEntityTag), nil
	}
}

// askTwiceAfterTheListingExpires asks for the recent runs, lets the shared listing expire, and asks
// again.
func askTwiceAfterTheListingExpires(provider *provider) (first, second []workflows.Run, err error) {
	now := time.Now()
	provider.now = func() time.Time { return now }
	if first, err = provider.recentRuns(storefront); err != nil {
		return nil, nil, err
	}
	now = now.Add(recentRunsLifetime)
	second, err = provider.recentRuns(storefront)
	return first, second, err
}

func TestRecentRunsFirstRequestSendsNoEntityTag(t *testing.T) {
	stub := stubShell(t, runsWithEntityTag)

	_, err := newProvider(nil).recentRuns(storefront)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, listingCommand(recentRunsEndpoint))
}

func TestRecentRunsSendsTheEntityTagOfTheLastAnswerWhenAskedAgain(t *testing.T) {
	stub := stubShell(t, runsWithEntityTag)

	askTwiceAfterTheListingExpires(newProvider(nil))

	stub.assertCommands(t,
		listingCommand(recentRunsEndpoint),
		[]string{"gh", "api", "-i", "-H", "If-None-Match: " + runsEntityTag, recentRunsEndpoint},
	)
}

func TestRecentRunsKeepsTheRunsOfTheLastAnswerWhenGitHubSaysNothingChanged(t *testing.T) {
	stubShellWith(t, answerWithEntityTagThenFail(errorOfNotModified))

	first, second, err := askTwiceAfterTheListingExpires(newProvider(nil))

	if err != nil || len(first) != 2 || !reflect.DeepEqual(second, first) {
		t.Fatalf("first = %+v, second = %+v, error = %v", first, second, err)
	}
}

func TestRecentRunsReportsAnyOtherFailureEvenWhenAnEntityTagIsKept(t *testing.T) {
	failure := errors.New("gh: HTTP 502")
	stubShellWith(t, answerWithEntityTagThenFail(failure))

	_, _, err := askTwiceAfterTheListingExpires(newProvider(nil))

	if err != failure {
		t.Fatalf("error = %v, expected %v", err, failure)
	}
}

func TestRecentRunsReportsAFailureThatOnlyMentionsNotModifiedEvenWhenAnEntityTagIsKept(t *testing.T) {
	failure := errors.New("gh: proxy error (HTTP 502)\nupstream said HTTP 304 earlier")
	stubShellWith(t, answerWithEntityTagThenFail(failure))

	_, _, err := askTwiceAfterTheListingExpires(newProvider(nil))

	if err != failure {
		t.Fatalf("error = %v, expected %v", err, failure)
	}
}

func TestRunsNarrowedByGitHubSendTheEntityTagOfTheLastAnswerToo(t *testing.T) {
	stub := stubShell(t, runsWithEntityTag)
	provider := newProvider(nil)
	query := workflows.RunQuery{Repository: storefront, WorkflowFile: "deploy.yaml", Limit: 20}
	endpoint := "repos/acme/storefront/actions/workflows/deploy.yaml/runs?per_page=20"

	provider.Runs(query)
	provider.Runs(query)

	stub.assertCommands(t,
		listingCommand(endpoint),
		[]string{"gh", "api", "-i", "-H", "If-None-Match: " + runsEntityTag, endpoint},
	)
}

func TestParseResponseReadsTheEntityTagAndTheBody(t *testing.T) {
	parsed, err := parseResponse([]byte(runsWithEntityTag))

	expected := response{etag: runsEntityTag, body: []byte(runsResponse)}
	if err != nil || !reflect.DeepEqual(parsed, expected) {
		t.Fatalf("response = %+v, error = %v", parsed, err)
	}
}

func TestParseResponseRejectsOutputWithoutHeaders(t *testing.T) {
	_, err := parseResponse([]byte(runsResponse))

	if err == nil {
		t.Fatal("expected an error")
	}
}
