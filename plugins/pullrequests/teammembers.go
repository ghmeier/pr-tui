package pullrequests

import (
	"sync"
	"time"
)

// teamMemberLifetime is how long a listing of a team's members is used before it is listed again.
// A team changes rarely, and listing it on every refresh is a request for each owner.
const teamMemberLifetime = time.Hour

// teamMemberCache remembers the review team's members of each owner, or that listing them failed.
// Board loads run on background goroutines, so the mutex guards the entries.
type teamMemberCache struct {
	now     func() time.Time
	mutex   sync.Mutex
	entries map[string]rememberedMembers
}

type rememberedMembers struct {
	logins   []string
	listedAt time.Time
}

// newTeamMemberCache reads the time from now, or from the system clock when now is nil.
func newTeamMemberCache(now func() time.Time) *teamMemberCache {
	if now == nil {
		now = time.Now
	}
	return &teamMemberCache{now: now, entries: map[string]rememberedMembers{}}
}

// lookup returns the members listed for the owner, unless they were listed too long ago.
func (cache *teamMemberCache) lookup(owner string) ([]string, bool) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	entry, found := cache.entries[owner]
	if !found || cache.now().Sub(entry.listedAt) >= teamMemberLifetime {
		return nil, false
	}
	return entry.logins, true
}

func (cache *teamMemberCache) remember(owner string, logins []string) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.entries[owner] = rememberedMembers{logins: logins, listedAt: cache.now()}
}
