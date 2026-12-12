package pullrequests

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/ui"
)

type commentThread struct {
	root    ReviewComment
	replies []ReviewComment
}

type threadKey struct {
	path string
	side CommentSide
	line int
}

func groupThreads(comments []ReviewComment) map[threadKey][]*commentThread {
	threads := map[threadKey][]*commentThread{}
	byRoot := map[int64]*commentThread{}
	for _, comment := range comments {
		if comment.InReplyTo == 0 && (comment.WholeFile || comment.Line > 0) {
			thread := &commentThread{root: comment}
			byRoot[comment.ID] = thread
			key := threadKey{comment.Path, comment.Side, comment.Line}
			if comment.WholeFile {
				key = wholeFileThreadKey(comment.Path)
			}
			threads[key] = append(threads[key], thread)
		}
	}
	for _, comment := range comments {
		if thread := byRoot[comment.InReplyTo]; thread != nil {
			thread.replies = append(thread.replies, comment)
		}
	}
	return threads
}

func wholeFileThreadKey(path string) threadKey {
	return threadKey{path, CommentSideNew, 0}
}

var commentSanitizer = strings.NewReplacer("\r", "", "\x1b", "", "\t", "    ")

func authorHeading(author string, created time.Time, details ...string) string {
	return ui.BoldStyle.Render(author) + ui.DimStyle.Render(strings.Join(append([]string{"", ui.AgeText(created)}, details...), " · "))
}

func (thread commentThread) render(width int) []string {
	var lines []string
	for index, comment := range append([]ReviewComment{thread.root}, thread.replies...) {
		corner := "┌ "
		if index > 0 {
			corner = "├ "
		}
		lines = append(lines, ui.YellowStyle.Render(corner)+authorHeading(comment.Author, comment.CreatedAt))
		body := commentSanitizer.Replace(strings.TrimSpace(comment.Body))
		for _, text := range strings.Split(ansi.Wrap(body, max(width-2, 10), ""), "\n") {
			lines = append(lines, ui.YellowStyle.Render("│ ")+text)
		}
	}
	return lines
}

func (draft DraftComment) render(width int) []string {
	return draft.renderUnder("pending", width)
}

func (draft DraftComment) renderOutdated(width int) []string {
	place := fmt.Sprintf("%s:%d", draft.Path, draft.Line)
	if draft.WholeFile {
		place = draft.Path + " (whole file)"
	}
	return draft.renderUnder("pending · outdated · "+place, width)
}

func (draft DraftComment) renderUnder(heading string, width int) []string {
	lines := []string{ui.YellowStyle.Render("┌ ") + ui.BoldStyle.Render(heading)}
	body := commentSanitizer.Replace(strings.TrimSpace(draft.Body))
	for _, text := range strings.Split(ansi.Wrap(body, max(width-2, 10), ""), "\n") {
		lines = append(lines, ui.YellowStyle.Render("│ ")+text)
	}
	return lines
}

func (thread commentThread) replyTarget() CommentTarget {
	root := thread.root
	return CommentTarget{
		Path: root.Path, Line: root.Line, Side: root.Side, WholeFile: root.WholeFile, ReplyTo: root.ID, ReplyAuthor: root.Author,
	}
}

func (line diffLine) threadKeys(path string) []threadKey {
	switch line.kind {
	case fileLine:
		return []threadKey{wholeFileThreadKey(path)}
	case removedLine:
		return []threadKey{{path, CommentSideOld, line.oldNumber}}
	case addedLine:
		return []threadKey{{path, CommentSideNew, line.newNumber}}
	case contextLine:
		return []threadKey{{path, CommentSideNew, line.newNumber}, {path, CommentSideOld, line.oldNumber}}
	}
	return nil
}

func (row viewRow) isComment() bool {
	return row.thread != nil || row.draft != nil
}

type viewRow struct {
	left    int
	right   int
	thread  *commentThread
	draft   *DraftComment
	comment string
	part    int
}
