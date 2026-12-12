package pullrequests

import (
	"slices"
	"sync"
)

type pendingReviews struct {
	mutex   sync.Mutex
	entries map[string]*pendingReview
	version int
}

type pendingReview struct {
	drafts      []DraftComment
	body        string
	submissions int
	submitting  bool
}

func newPendingReviews() *pendingReviews {
	return &pendingReviews{entries: map[string]*pendingReview{}}
}

func (reviews *pendingReviews) entry(url string) *pendingReview {
	entry := reviews.entries[url]
	if entry == nil {
		entry = &pendingReview{}
		reviews.entries[url] = entry
	}
	return entry
}

func (draft DraftComment) target() CommentTarget {
	return CommentTarget{Path: draft.Path, Line: draft.Line, Side: draft.Side, WholeFile: draft.WholeFile}
}

func (reviews *pendingReviews) drafts(url string) []DraftComment {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	return slices.Clone(reviews.entry(url).drafts)
}

func (reviews *pendingReviews) count(url string) int {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	return len(reviews.entry(url).drafts)
}

func (reviews *pendingReviews) draftFor(url string, target CommentTarget) (DraftComment, bool) {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	for _, draft := range reviews.entry(url).drafts {
		if draft.target() == target {
			return draft, true
		}
	}
	return DraftComment{}, false
}

func (reviews *pendingReviews) save(url string, draft DraftComment) int {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	entry := reviews.entry(url)
	if index := slices.IndexFunc(entry.drafts, func(existing DraftComment) bool { return existing.target() == draft.target() }); index >= 0 {
		entry.drafts[index] = draft
	} else {
		entry.drafts = append(entry.drafts, draft)
	}
	reviews.version++
	return len(entry.drafts)
}

func (reviews *pendingReviews) remove(url string, target CommentTarget) {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	entry := reviews.entry(url)
	entry.drafts = slices.DeleteFunc(entry.drafts, func(draft DraftComment) bool { return draft.target() == target })
	reviews.version++
}

func (reviews *pendingReviews) body(url string) string {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	return reviews.entry(url).body
}

func (reviews *pendingReviews) setBody(url, body string) {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	reviews.entry(url).body = body
	reviews.version++
}

func (reviews *pendingReviews) beginSubmission(url string) bool {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	entry := reviews.entry(url)
	if entry.submitting {
		return false
	}
	entry.submitting = true
	return true
}

func (reviews *pendingReviews) endSubmission(url string) {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	reviews.entry(url).submitting = false
}

func (reviews *pendingReviews) submitted(url string, sent Review) {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	entry := reviews.entry(url)
	entry.drafts = slices.DeleteFunc(entry.drafts, func(draft DraftComment) bool { return slices.Contains(sent.Comments, draft) })
	if entry.body == sent.Body {
		entry.body = ""
	}
	entry.submissions++
	reviews.version++
}

func (reviews *pendingReviews) submissions(url string) int {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	return reviews.entry(url).submissions
}

func (reviews *pendingReviews) currentVersion() int {
	reviews.mutex.Lock()
	defer reviews.mutex.Unlock()
	return reviews.version
}
