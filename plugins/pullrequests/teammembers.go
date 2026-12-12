package pullrequests

import (
	"sync"
	"time"
)

const teamMemberLifetime = time.Hour

type teamMemberCache struct {
	now     func() time.Time
	mutex   sync.Mutex
	entries map[string]rememberedMembers
}

type rememberedMembers struct {
	logins   []string
	listedAt time.Time
}

func newTeamMemberCache(now func() time.Time) *teamMemberCache {
	if now == nil {
		now = time.Now
	}
	return &teamMemberCache{now: now, entries: map[string]rememberedMembers{}}
}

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
