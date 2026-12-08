package agentplans

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

var loginClockStart = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)

// resolverWithClock returns a resolver over the provider and the function that moves its clock.
func resolverWithClock(provider Provider) (*loginResolver, func(time.Duration)) {
	resolver := newLoginResolver(provider)
	now := loginClockStart
	resolver.now = func() time.Time { return now }
	return resolver, func(elapsed time.Duration) { now = now.Add(elapsed) }
}

func TestLoginsDoesNotAskAgainWithinTheRetryIntervalAfterAFailureAndDoesAfterwards(t *testing.T) {
	provider := &fakeProvider{loginByEmail: map[string]string{}, err: errors.New("the forge is unreachable")}
	resolver, advance := resolverWithClock(provider)
	commits := map[string]string{"guest@example.test": "bbb"}
	resolver.logins("/docs", commits)

	advance(retryInterval - time.Minute)
	resolver.logins("/docs", commits)
	withinInterval := len(provider.asked)
	advance(time.Minute)
	resolver.logins("/docs", commits)

	if withinInterval != 1 || len(provider.asked) != 2 {
		t.Fatalf("lookups = %d within the interval and %d after it, expected 1 and 2", withinInterval, len(provider.asked))
	}
}

func TestLoginsKeepsTheLoginsFoundBesideAFailureAndRetriesOnlyTheRestAfterTheInterval(t *testing.T) {
	provider := &fakeProvider{loginByEmail: map[string]string{"ada@example.test": "ada-l"}, err: errors.New("the forge is unreachable")}
	resolver, advance := resolverWithClock(provider)
	commits := map[string]string{"ada@example.test": "aaa", "guest@example.test": "bbb"}
	resolver.logins("/docs", commits)

	advance(retryInterval)
	logins := resolver.logins("/docs", commits)

	expected := [][]string{{"ada@example.test", "guest@example.test"}, {"guest@example.test"}}
	if !reflect.DeepEqual(provider.asked, expected) {
		t.Fatalf("provider asked about %v, expected %v", provider.asked, expected)
	}
	if logins["ada@example.test"] != provider.loginByEmail["ada@example.test"] {
		t.Fatalf("logins = %v", logins)
	}
}

func TestLoginsRemembersAnEmailTheForgeCouldNotMatchAndNeverAsksAgain(t *testing.T) {
	provider := &fakeProvider{loginByEmail: map[string]string{}}
	resolver, advance := resolverWithClock(provider)
	commits := map[string]string{"guest@example.test": "bbb"}
	resolver.logins("/docs", commits)

	advance(100 * retryInterval)
	resolver.logins("/docs", commits)

	if len(provider.asked) != 1 {
		t.Fatalf("provider asked about %v, expected one lookup", provider.asked)
	}
}

// blockingProvider holds every lookup until released, to show what else can run meanwhile.
type blockingProvider struct {
	started chan struct{}
	release chan struct{}
}

func (provider blockingProvider) Logins(directory string, commitByEmail map[string]string) (map[string]string, error) {
	provider.started <- struct{}{}
	<-provider.release
	found := map[string]string{}
	for email := range commitByEmail {
		found[email] = "login-of-" + email
	}
	return found, nil
}

func TestLoginsAnswersKnownEmailsWhileAnotherLookupIsStillRunning(t *testing.T) {
	provider := blockingProvider{started: make(chan struct{}, 2), release: make(chan struct{})}
	resolver := newLoginResolver(provider)
	resolver.loginByEmail["ada@example.test"] = "ada-l"
	slow := make(chan struct{})
	go func() {
		resolver.logins("/docs", map[string]string{"guest@example.test": "bbb"})
		close(slow)
	}()
	<-provider.started

	answered := make(chan map[string]string)
	go func() { answered <- resolver.logins("/docs", map[string]string{"ada@example.test": "aaa"}) }()

	select {
	case logins := <-answered:
		if logins["ada@example.test"] != resolver.loginByEmail["ada@example.test"] {
			t.Fatalf("logins = %v", logins)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a known email waited for a lookup that is still running")
	}
	close(provider.release)
	<-slow
}
