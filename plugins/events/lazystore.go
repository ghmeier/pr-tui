package events

import (
	"fmt"
	"sync"
	"time"
)

const pruneInterval = 24 * time.Hour

const pruneRetryInterval = time.Hour

type lazyStore struct {
	path        string
	keepDays    int
	now         func() time.Time
	pruneFailed func(error)

	mutex      sync.Mutex
	opened     *store
	openFailed error
	nextPrune  time.Time
}

func (lazy *lazyStore) use() (*store, error) {
	lazy.mutex.Lock()
	defer lazy.mutex.Unlock()
	if lazy.opened == nil && lazy.openFailed == nil {
		lazy.opened, lazy.openFailed = openStore(lazy.path)
	}
	if lazy.openFailed != nil {
		return nil, lazy.openFailed
	}
	if err := lazy.pruneWhenDue(); err != nil {
		lazy.pruneFailed(err)
	}
	return lazy.opened, nil
}

func (lazy *lazyStore) pruneWhenDue() error {
	current := lazy.now()
	if lazy.keepDays <= 0 || !current.After(lazy.nextPrune) {
		return nil
	}
	if err := lazy.opened.prune(current.AddDate(0, 0, -lazy.keepDays)); err != nil {
		lazy.nextPrune = current.Add(pruneRetryInterval)
		return fmt.Errorf("cannot delete old events from %s: %w", lazy.path, err)
	}
	lazy.nextPrune = current.Add(pruneInterval)
	return nil
}
