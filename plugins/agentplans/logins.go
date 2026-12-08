package agentplans

import (
	"sync"
	"time"
)

// retryInterval is how long an email whose lookup failed is left alone before it is asked about
// again, so an unreachable forge is not called on every refresh.
const retryInterval = time.Hour

// loginResolver turns commit author emails into account names through the provider, and
// remembers its answers, so that a refresh only asks about people it has not met.
type loginResolver struct {
	provider Provider
	// now is the clock that retries are measured by. Tests replace it.
	now func() time.Time
	// mutex guards the maps below. It is not held while the provider runs, because a lookup can take
	// seconds and would block every other load.
	mutex sync.Mutex
	// loginByEmail holds what the forge answered. An email maps to "" when the forge could not match it.
	loginByEmail map[string]string
	// retryAt holds, for each email whose lookup failed, the time it may be asked about again.
	retryAt map[string]time.Time
}

func newLoginResolver(provider Provider) *loginResolver {
	return &loginResolver{provider: provider, now: time.Now, loginByEmail: map[string]string{}, retryAt: map[string]time.Time{}}
}

// logins returns the account name of each email it knows, given a commit by which the provider
// can look up each email it has not been asked about yet. Whatever the provider found is
// remembered even beside an error. An email it did not find is remembered as unmatched when the
// lookup had no error. After an error it is asked about again once the retry interval has passed.
func (resolver *loginResolver) logins(directory string, commitByEmail map[string]string) map[string]string {
	if resolver == nil {
		return nil
	}
	unknown := resolver.unknown(commitByEmail)
	if len(unknown) > 0 {
		found, err := resolver.provider.Logins(directory, unknown)
		resolver.remember(unknown, found, err)
	}

	resolver.mutex.Lock()
	defer resolver.mutex.Unlock()
	result := map[string]string{}
	for email := range commitByEmail {
		if login := resolver.loginByEmail[email]; login != "" {
			result[email] = login
		}
	}
	return result
}

// unknown is the part of commitByEmail that is neither answered nor waiting out a failure.
func (resolver *loginResolver) unknown(commitByEmail map[string]string) map[string]string {
	resolver.mutex.Lock()
	defer resolver.mutex.Unlock()
	now := resolver.now()
	unknown := map[string]string{}
	for email, commit := range commitByEmail {
		if _, known := resolver.loginByEmail[email]; known {
			continue
		}
		if retryAt, failed := resolver.retryAt[email]; failed && now.Before(retryAt) {
			continue
		}
		unknown[email] = commit
	}
	return unknown
}

func (resolver *loginResolver) remember(asked, found map[string]string, err error) {
	resolver.mutex.Lock()
	defer resolver.mutex.Unlock()
	retryAt := resolver.now().Add(retryInterval)
	for email := range asked {
		if login, matched := found[email]; matched {
			resolver.loginByEmail[email] = login
			delete(resolver.retryAt, email)
		} else if err == nil {
			resolver.loginByEmail[email] = ""
			delete(resolver.retryAt, email)
		} else {
			resolver.retryAt[email] = retryAt
		}
	}
}
