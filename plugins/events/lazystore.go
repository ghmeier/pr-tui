package events

import (
	"fmt"
	"sync"
	"time"
)

// pruneInterval is how long a running prs waits before deleting old events again.
const pruneInterval = 24 * time.Hour

// lazyStore opens the history on first use rather than when the plugin is set up, so that
// commands which only read the configuration, such as --setup and --once, leave the file system
// alone. It also deletes old events at that first use and once a day after, which a prs left
// running for weeks needs. Uses come from background goroutines, so a mutex guards the state.
type lazyStore struct {
	path     string
	keepDays int
	now      func() time.Time

	mutex      sync.Mutex
	opened     *store
	openFailed error
	attempted  bool
	lastPruned time.Time
}

// use returns the store, opening it the first time. A failure to open is remembered and returned
// by every later use, because trying again on each event would only repeat the same failure.
func (lazy *lazyStore) use() (*store, error) {
	lazy.mutex.Lock()
	defer lazy.mutex.Unlock()
	if !lazy.attempted {
		lazy.attempted = true
		lazy.opened, lazy.openFailed = openStore(lazy.path)
	}
	if lazy.openFailed != nil {
		return nil, lazy.openFailed
	}
	if err := lazy.pruneWhenDue(); err != nil {
		return nil, err
	}
	return lazy.opened, nil
}

func (lazy *lazyStore) pruneWhenDue() error {
	current := lazy.now()
	if lazy.keepDays <= 0 || (!lazy.lastPruned.IsZero() && current.Sub(lazy.lastPruned) <= pruneInterval) {
		return nil
	}
	if err := lazy.opened.prune(current.AddDate(0, 0, -lazy.keepDays)); err != nil {
		return fmt.Errorf("cannot delete old events from %s: %w", lazy.path, err)
	}
	lazy.lastPruned = current
	return nil
}
