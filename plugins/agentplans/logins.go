package agentplans

import "sync"

// loginResolver turns commit author emails into account names through the provider, and
// remembers every answer, so that a refresh only asks about people it has not met.
type loginResolver struct {
	provider Provider
	// mutex guards loginByEmail and is held during a lookup, so that two loads at the same time
	// do not ask about the same email twice. A loaded email maps to "" when the forge could not
	// match it.
	mutex        sync.Mutex
	loginByEmail map[string]string
}

func newLoginResolver(provider Provider) *loginResolver {
	return &loginResolver{provider: provider, loginByEmail: map[string]string{}}
}

// logins returns the account name of each email it knows, given a commit by which the provider
// can look up each email it has not been asked about yet. An error from the provider leaves
// everything unknown and nothing remembered, so the next load asks again.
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
		if err == nil {
			for email := range unknown {
				resolver.loginByEmail[email] = found[email]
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
