package claude

import (
	"sync"
	"time"
)

// discoveryCache remembers what finding and reading a session's transcript cost, so that the next
// listing only redoes what changed. Sessions are described on separate goroutines, so a mutex
// guards every map. A nil cache remembers nothing.
type discoveryCache struct {
	mutex                 sync.Mutex
	pathBySession         map[string]string
	scanByPath            map[string]cachedScan
	repositoryByDirectory map[string]string
}

// cachedScan is a transcript's scan with the size and modification time of the file it read, which
// change whenever Claude Code appends to the transcript.
type cachedScan struct {
	size         int64
	modifiedTime time.Time
	scan         transcript
}

func newDiscoveryCache() *discoveryCache {
	return &discoveryCache{
		pathBySession:         map[string]string{},
		scanByPath:            map[string]cachedScan{},
		repositoryByDirectory: map[string]string{},
	}
}

func (cache *discoveryCache) path(sessionID string) (string, bool) {
	if cache == nil {
		return "", false
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	path, found := cache.pathBySession[sessionID]
	return path, found
}

func (cache *discoveryCache) rememberPath(sessionID, path string) {
	if cache == nil {
		return
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.pathBySession[sessionID] = path
}

func (cache *discoveryCache) scan(path string, size int64, modifiedTime time.Time) (transcript, bool) {
	if cache == nil {
		return transcript{}, false
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cached, found := cache.scanByPath[path]
	if !found || cached.size != size || !cached.modifiedTime.Equal(modifiedTime) {
		return transcript{}, false
	}
	return cached.scan, true
}

func (cache *discoveryCache) rememberScan(path string, size int64, modifiedTime time.Time, scan transcript) {
	if cache == nil {
		return
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.scanByPath[path] = cachedScan{size: size, modifiedTime: modifiedTime, scan: scan}
}

func (cache *discoveryCache) repository(directory string) (string, bool) {
	if cache == nil {
		return "", false
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	repository, found := cache.repositoryByDirectory[directory]
	return repository, found
}

func (cache *discoveryCache) rememberRepository(directory, repository string) {
	if cache == nil {
		return
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.repositoryByDirectory[directory] = repository
}

// retain forgets everything about sessions and directories that are no longer live, so the maps
// stay as large as the list of sessions.
func (cache *discoveryCache) retain(liveSessions, liveDirectories map[string]bool) {
	if cache == nil {
		return
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	livePaths := map[string]bool{}
	for sessionID, path := range cache.pathBySession {
		if liveSessions[sessionID] {
			livePaths[path] = true
		} else {
			delete(cache.pathBySession, sessionID)
		}
	}
	for path := range cache.scanByPath {
		if !livePaths[path] {
			delete(cache.scanByPath, path)
		}
	}
	for directory := range cache.repositoryByDirectory {
		if !liveDirectories[directory] {
			delete(cache.repositoryByDirectory, directory)
		}
	}
}
