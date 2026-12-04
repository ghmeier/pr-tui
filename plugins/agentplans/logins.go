package agentplans

import "sync"

// loginResolver turns commit author emails into account names through the provider, and
// remembers its answers, so that a refresh only asks about people it has not met.
type loginResolver struct {
	provider Provider
	// mutex guards loginByEmail. It is held across the whole lookup on purpose: a load that starts
	// meanwhile waits, then finds the answers cached instead of asking about the same emails again.
	// An email maps to "" when the forge could not match it.
	mutex        sync.Mutex
	loginByEmail map[string]string
}

func newLoginResolver(provider Provider) *loginResolver {
	return &loginResolver{provider: provider, loginByEmail: map[string]string{}}
}

// logins returns the account name of each email it knows, given a commit by which the provider
// can look up each email it has not been asked about yet. Whatever the provider found is
// remembered even beside an error, but an email it did not find is remembered as unmatched only
// when the lookup had no error, so the next load asks again about the ones that may have failed.
func (resolver *loginResolver) logins(directory string, commitByEmail map[string]string) map[string]string {
	if resolver == nil {
		return nil
	}
	resolver.mutex.Lock()
	defer resolver.mutex.Unlock()
	unknown := map[string]string{}
	for email, commit := range commitByEmail {
		if _, known := resolver.loginByEmail[email]; !known {
			unknown[email] = commit
		}
	}
	if len(unknown) > 0 {
		found, err := resolver.provider.Logins(directory, unknown)
		for email, login := range found {
			resolver.loginByEmail[email] = login
		}
		if err == nil {
			for email := range unknown {
				if _, matched := found[email]; !matched {
					resolver.loginByEmail[email] = ""
				}
			}
		}
	}
	result := map[string]string{}
	for email := range commitByEmail {
		if login := resolver.loginByEmail[email]; login != "" {
			result[email] = login
		}
	}
	return result
}
