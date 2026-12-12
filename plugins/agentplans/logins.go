package agentplans

import (
	"sync"
	"time"
)

const retryInterval = time.Hour

type loginResolver struct {
	provider     Provider
	now          func() time.Time
	mutex        sync.Mutex
	loginByEmail map[string]string
	retryAt      map[string]time.Time
}

func newLoginResolver(provider Provider) *loginResolver {
	return &loginResolver{provider: provider, now: time.Now, loginByEmail: map[string]string{}, retryAt: map[string]time.Time{}}
}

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
