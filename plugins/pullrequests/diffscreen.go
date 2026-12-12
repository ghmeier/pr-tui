package pullrequests

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

type (
	diffLoadedMessage struct {
		pullRequest PullRequest
		// load numbers the request that this answers, so that a slower answer to an earlier one
		// does not replace a later one.
		load int
		diff loadedDiff
		err  error
	}
	commentsLoadedMessage struct {
		url string
		// load numbers the request that this answers, so that a slower answer to an earlier one
		// does not replace a later one.
		load     int
		comments []ReviewComment
		err      error
	}
	// leaveConfirmedMessage is what the host's confirmation sends back, to the screen that asked,
	// once the person agreed to leave with comments pending.
	leaveConfirmedMessage struct{ screen *diffScreen }
	commentPostedMessage  struct {
		url    string
		target CommentTarget
		body   string
		// commit is the head commit the comment was posted against.
		commit string
		err    error
	}
)

// loadedDiff is a pull request's files as loaded, with the commit that the diff was taken from.
// A line comment has to name that commit, because the pull request on the board may have moved
// on since.
type loadedDiff struct {
	files      []diffFile
	headCommit string
}

// diffCache holds the last diff loaded for each pull request, to show while a newer one loads.
// It outlives the diff screens, and is written by the command that loads a diff, which may
// finish after its screen was closed. The mutex is what makes that safe.
type diffCache struct {
	mutex   sync.Mutex
	entries map[string]cachedDiff
	loads   int
}

// cachedDiff is a diff with the number of the load that fetched it.
type cachedDiff struct {
	diff loadedDiff
	load int
}

func newDiffCache() *diffCache {
	return &diffCache{entries: map[string]cachedDiff{}}
}

// nextLoad numbers a load of a diff. The numbers rise across every screen, so that a slow load
// started by a screen that has since closed ranks before the one of the screen opened after it.
func (cache *diffCache) nextLoad() int {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.loads++
	return cache.loads
}

func (cache *diffCache) lookup(pr PullRequest) (loadedDiff, bool) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	entry, found := cache.entries[pr.URL]
	return entry.diff, found
}

// store keeps the diff unless one from a later load is already there.
func (cache *diffCache) store(pr PullRequest, diff loadedDiff, load int) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if existing, found := cache.entries[pr.URL]; found && existing.load > load {
		return
	}
	cache.entries[pr.URL] = cachedDiff{diff: diff, load: load}
}

// forget drops a pull request's diff, for a pull request that left the board.
func (cache *diffCache) forget(pr PullRequest) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	delete(cache.entries, pr.URL)
}

// retainOnly drops the diffs of every pull request that is not in the list, so that the cache does
// not grow with each pull request that was ever opened.
func (cache *diffCache) retainOnly(pullRequests []PullRequest) {
	open := make(map[string]bool, len(pullRequests))
	for _, pr := range pullRequests {
		open[pr.URL] = true
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	for url := range cache.entries {
		if !open[url] {
			delete(cache.entries, url)
		}
	}
}

func (board *pullRequestBoard) loadDiff(pr PullRequest, load int) tea.Cmd {
	return func() tea.Msg {
		text, headCommit, err := board.provider.Diff(pr)
		diff := loadedDiff{files: parseDiff(text), headCommit: headCommit}
		if err == nil {
			board.diffs.store(pr, diff, load)
		}
		return diffLoadedMessage{pullRequest: pr, load: load, diff: diff, err: err}
	}
}

func (board *pullRequestBoard) loadComments(pr PullRequest, load int) tea.Cmd {
	return func() tea.Msg {
		comments, err := board.provider.Comments(pr)
		return commentsLoadedMessage{url: pr.URL, load: load, comments: comments, err: err}
	}
}

// sendComment posts the comment and puts the outcome on the board as a notice, because the screen
// that wrote the comment may have been closed by the time it finishes. A failure notice carries the
// start of the comment, so that its text is not lost with the screen, and is the only report of the
// failure: the screen keeps the text for another try without saying anything itself.
func (board *pullRequestBoard) sendComment(selection plugin.Selection, pr PullRequest, target CommentTarget, body string) tea.Cmd {
	return func() tea.Msg {
		err := board.provider.PostComment(pr, target, body)
		posted := commentPostedMessage{url: pr.URL, target: target, body: body, commit: pr.HeadCommit, err: err}
		if err != nil {
			notice := "Failed: " + ui.FirstLine(err) + " · the comment began: " + ui.FirstLineOfText(body)
			return withBoardEffect(selection, plugin.Effect{Notice: notice}, posted)
		}
		return withBoardEffect(selection, plugin.Effect{
			Notice: "Comment posted on " + target.label(), RefreshRow: selection.Row, After: board.pollTimelineSoon(),
		}, posted)
	}
}

// withBoardEffect carries out an effect on the board and also delivers the message to the screen,
// so that the outcome is reported even when the screen that asked has been closed.
func withBoardEffect(selection plugin.Selection, effect plugin.Effect, message tea.Msg) tea.Msg {
	return tea.BatchMsg{selection.Run(effect), func() tea.Msg { return message }}
}

// diffScreen shows a pull request's diff, file by file, with its review comments and the
// comments pending in the review. It learns its size from View, which is drawn after every
// update, so a key that depends on the size uses the size of the last drawing.
type diffScreen struct {
	commentOutbox
	// lineCount is the loaded value of the Lines column, or nil.
	lineCount any
	width     int
	height    int
	files     []diffFile
	loading   bool
	// refreshing is true while a newer diff loads behind the cached one on screen.
	refreshing bool
	fileCursor int
	fileOffset int
	diffOffset int
	// splitDiff is the layout preference for files with two sides.
	splitDiff bool
	// splitOneSided holds the paths of one-sided files the person chose to see split.
	splitOneSided map[string]bool
	diffCursor    int
	threads       map[threadKey][]*commentThread

	// rows is the selected file laid out for the current layout and width. It is rebuilt only
	// when rowsKey changes, because wrapping every line of a large file on each key would be slow.
	rows      []viewRow
	rowsKey   rowsKey
	rowsBuilt bool
	// dataVersion changes whenever the files or the comment threads are replaced.
	dataVersion int

	commentOnOldSide bool
	// drag is the rows selected with the mouse, or nil. It is dropped when the rows are laid out
	// again and on the next key, because it names rows.
	drag *dragSelection
	// clicks recognises a double click on a line.
	clicks ui.Clicks
	// seenSubmissions is how many reviews of this pull request had been submitted when the
	// comments were last loaded.
	seenSubmissions int
	// diffLoad numbers the diff load that this screen last started or applied, and only an answer
	// to it or to a later one is shown.
	diffLoad int
	// commentLoads counts the fetches of the comments, and only the answer to the latest one is
	// shown.
	commentLoads int
}

func (board *pullRequestBoard) newDiffScreen(selection plugin.Selection) *diffScreen {
	pr := pullRequestOf(selection)
	screen := &diffScreen{
		commentOutbox: newCommentOutbox(board, selection), lineCount: selection.Data(linesHeader),
		splitDiff: true, width: 120, height: 30, seenSubmissions: board.reviews.submissions(pr.URL),
	}
	if diff, cached := board.diffs.lookup(pr); cached {
		screen.files, screen.refreshing = diff.files, true
		screen.useHeadCommit(diff.headCommit)
	} else {
		screen.loading = true
	}
	return screen
}

// useHeadCommit makes the screen's pull request carry the commit that the diff on screen was
// taken from, so that a line comment lands on the line that was shown.
func (screen *diffScreen) useHeadCommit(commit string) {
	if commit != "" {
		screen.pullRequest.HeadCommit = commit
	}
}

// loadComments fetches the comments, and makes any fetch started before this one stale.
func (screen *diffScreen) loadComments() tea.Cmd {
	screen.commentLoads++
	return screen.board.loadComments(screen.pullRequest, screen.commentLoads)
}

func (screen *diffScreen) Init() tea.Cmd {
	screen.diffLoad = screen.board.diffs.nextLoad()
	return tea.Batch(screen.board.loadDiff(screen.pullRequest, screen.diffLoad), screen.loadComments())
}

// selectedFile is the file being shown, if there is one.
func (screen *diffScreen) selectedFile() (diffFile, bool) {
	if screen.fileCursor < 0 || screen.fileCursor >= len(screen.files) {
		return diffFile{}, false
	}
	return screen.files[screen.fileCursor], true
}

// showsSplit is whether the file being shown is laid out side by side. A one-sided file
// is unified unless the person asked otherwise for that file.
func (screen *diffScreen) showsSplit() bool {
	file, found := screen.selectedFile()
	if found && file.oneSided {
		return screen.splitOneSided[file.path]
	}
	return screen.splitDiff
}

func (screen *diffScreen) toggleLayout() {
	file, found := screen.selectedFile()
	switch {
	case !found:
	case !file.oneSided:
		screen.splitDiff = !screen.splitDiff
	case screen.splitOneSided[file.path]:
		delete(screen.splitOneSided, file.path)
	default:
		if screen.splitOneSided == nil {
			screen.splitOneSided = map[string]bool{}
		}
		screen.splitOneSided[file.path] = true
	}
}

// replaceFiles shows a newly loaded diff. It stays on the same file, and on the same line
// of it where that line still exists.
func (screen *diffScreen) replaceFiles(files []diffFile) {
	var keptPath string
	var keptLine *diffLine
	if file, found := screen.selectedFile(); found {
		keptPath = file.path
		if index := screen.cursorLine(); index >= 0 && file.lines[index].kind >= contextLine {
			keptLine = &file.lines[index]
		}
	}
	screen.files = files
	screen.dataVersion++
	fileIndex := slices.IndexFunc(files, func(file diffFile) bool { return file.path == keptPath })
	if fileIndex < 0 {
		screen.fileCursor, screen.diffCursor, screen.diffOffset = 0, 0, 0
		return
	}
	screen.fileCursor = fileIndex
	if keptLine == nil {
		return
	}
	screen.rebuildRows()
	lineIndex := slices.IndexFunc(files[fileIndex].lines, func(line diffLine) bool {
		return line.kind == keptLine.kind && line.oldNumber == keptLine.oldNumber && line.newNumber == keptLine.newNumber
	})
	if lineIndex >= 0 {
		screen.diffCursor = screen.rowForLine(lineIndex)
	}
}

// draftIsOutdatedIn says whether a pending comment whose line is not in the diff is shown at the
// top of this file: the comment's own file when it is still in the diff, and otherwise the first.
func (screen *diffScreen) draftIsOutdatedIn(draft DraftComment, file diffFile) bool {
	if slices.ContainsFunc(screen.files, func(other diffFile) bool { return other.path == draft.Path }) {
		return file.path == draft.Path
	}
	return screen.fileCursor == 0
}

func (screen *diffScreen) diffRows() int {
	return max(screen.height-1, 1)
}

func (screen *diffScreen) fileListWidth() int {
	widest := 0
	for _, file := range screen.files {
		widest = max(widest, lipgloss.Width(ui.PlainText(file.listSegments(screen.width))))
	}
	if screen.showsSplit() {
		return min(widest, max(20, screen.width/4))
	}
	return min(widest, max(20, screen.width*2/5))
}

// rowsKey is everything the rows depend on that can change while the screen is open.
type rowsKey struct {
	fileCursor  int
	splitDiff   bool
	width       int
	dataVersion int
	// reviewVersion changes when a pending comment is added, edited, removed, or submitted.
	reviewVersion int
}

// sameDrawing is whether the other key draws every line of its file the way this one does.
func (key rowsKey) sameDrawing(other rowsKey) bool {
	return key.fileCursor == other.fileCursor && key.splitDiff == other.splitDiff && key.width == other.width
}

func (screen *diffScreen) diffWidth() int {
	return max(screen.width-screen.fileListWidth()-splitSeparatorWidth, 1)
}

func (screen *diffScreen) diffRowCount() int {
	return len(screen.rows)
}

// rebuildRows lays out the selected file for the current layout and width, with each
// comment thread and pending comment directly under the line they are attached to. A line too
// long for the width takes a row for each of its wrapped parts.
func (screen *diffScreen) rebuildRows() {
	key := rowsKey{screen.fileCursor, screen.showsSplit(), screen.width, screen.dataVersion, screen.board.reviews.currentVersion()}
	if screen.rowsBuilt && key == screen.rowsKey {
		return
	}
	// A resize moves the rows around, so the cursor follows its line. Any other change starts
	// from wherever the caller put the cursor.
	keptLine := -1
	if screen.rowsBuilt && key.width != screen.rowsKey.width {
		previous := screen.rowsKey
		previous.width = key.width
		if previous == key {
			keptLine = screen.cursorLine()
		}
	}
	// A change of comments or review does not change how a line is drawn, so the drawings are kept.
	if !screen.rowsBuilt || !key.sameDrawing(screen.rowsKey) {
		if file, found := screen.selectedFile(); found {
			file.drawn.forget()
		}
	}
	screen.rowsKey, screen.rowsBuilt = key, true
	screen.rows, screen.drag = nil, nil
	defer func() {
		if keptLine >= 0 {
			screen.diffCursor = screen.rowForLine(keptLine)
		}
	}()
	if len(screen.files) == 0 {
		return
	}
	diffWidth := screen.diffWidth()
	file := screen.files[screen.fileCursor]
	commentWidth := max(screen.width-screen.fileListWidth()-7, 20)
	pending := map[threadKey][]DraftComment{}
	anchored := map[threadKey]bool{}
	for _, line := range file.lines {
		for _, key := range line.threadKeys(file.path) {
			anchored[key] = true
		}
	}
	drafts := screen.board.reviews.drafts(screen.pullRequest.URL)
	for _, draft := range drafts {
		key := threadKey{draft.Path, draft.Side, draft.Line}
		if anchored[key] {
			pending[key] = append(pending[key], draft)
		} else if screen.draftIsOutdatedIn(draft, file) {
			for _, text := range draft.renderOutdated(commentWidth) {
				screen.rows = append(screen.rows, viewRow{left: -1, right: -1, draft: &draft, comment: text})
			}
		}
	}
	appendThreads := func(lineIndex int) {
		for _, key := range file.lines[lineIndex].threadKeys(file.path) {
			for _, thread := range screen.threads[key] {
				for _, text := range thread.render(commentWidth) {
					screen.rows = append(screen.rows, viewRow{left: lineIndex, right: lineIndex, thread: thread, comment: text})
				}
			}
			for _, draft := range pending[key] {
				for _, text := range draft.render(commentWidth) {
					screen.rows = append(screen.rows, viewRow{left: lineIndex, right: lineIndex, draft: &draft, comment: text})
				}
			}
		}
	}
	if !screen.showsSplit() {
		for index, line := range file.lines {
			for part := range len(line.parts(diffWidth)) {
				screen.rows = append(screen.rows, viewRow{left: index, right: index, part: part})
			}
			appendThreads(index)
		}
		return
	}
	for _, row := range file.splitRows {
		for part := range file.splitRowHeight(row, diffWidth) {
			screen.rows = append(screen.rows, viewRow{left: row.left, right: row.right, part: part})
		}
		if row.left >= 0 {
			appendThreads(row.left)
		}
		if row.right >= 0 && row.right != row.left {
			appendThreads(row.right)
		}
	}
}

// cursorLine is the index of the diff line under the cursor, or -1. A side-by-side row
// with a line on each side resolves to the new line unless the old side is chosen.
func (screen *diffScreen) cursorLine() int {
	if screen.diffCursor < 0 || screen.diffCursor >= len(screen.rows) {
		return -1
	}
	row := screen.rows[screen.diffCursor]
	if row.right < 0 || (screen.commentOnOldSide && row.left >= 0) {
		return row.left
	}
	return row.right
}

func (screen *diffScreen) rowForLine(line int) int {
	for index, row := range screen.rows {
		if !row.isComment() && (row.left == line || row.right == line) {
			return index
		}
	}
	return 0
}

func (screen *diffScreen) cursorCommentTarget() (CommentTarget, bool) {
	if screen.diffCursor >= 0 && screen.diffCursor < len(screen.rows) {
		switch row := screen.rows[screen.diffCursor]; {
		case row.thread != nil:
			return row.thread.replyTarget(), true
		case row.draft != nil:
			return row.draft.target(), true
		}
	}
	index := screen.cursorLine()
	if index < 0 {
		return CommentTarget{}, false
	}
	file := screen.files[screen.fileCursor]
	switch line := file.lines[index]; line.kind {
	case fileLine:
		return CommentTarget{Path: file.path, WholeFile: true}, true
	case removedLine:
		return CommentTarget{Path: file.path, Line: line.oldNumber, Side: CommentSideOld}, true
	case addedLine, contextLine:
		return CommentTarget{Path: file.path, Line: line.newNumber, Side: CommentSideNew}, true
	}
	return CommentTarget{}, false
}

// comment writes in the editor. Editing a pending comment saves the change. A new comment on a
// code line or a whole file, or a reply on a posted thread, asks where the text goes once it is
// written.
func (screen *diffScreen) comment() tea.Cmd {
	target, isCodeLine := screen.cursorCommentTarget()
	commit := screen.commitFor(target)
	switch {
	case !isCodeLine:
		return screen.say("Move to a code line to comment on it.")
	case target.ReplyTo != 0:
		return screen.reply(target, commit)
	}
	return screen.writePendingComment(target, commit)
}

func (screen *diffScreen) writePendingComment(target CommentTarget, commit string) tea.Cmd {
	url := screen.pullRequest.URL
	existing, isPending := screen.board.reviews.draftFor(url, target)
	opening := existing.Body
	if !isPending {
		opening = screen.keptComments[target].body
	}
	return screen.editComment(opening, func(text string) tea.Cmd {
		switch {
		case text == "" && isPending:
			screen.board.reviews.remove(url, target)
			return screen.say("Pending comment removed.")
		case text == "":
			delete(screen.keptComments, target)
			return screen.say("Comment discarded.")
		case isPending:
			screen.board.reviews.save(url, draftCommentFor(target, commit, text))
			return screen.say("Pending comment updated.")
		}
		return screen.askWhereCommentGoes(target, commit, text)
	})
}

func (screen *diffScreen) reply(target CommentTarget, commit string) tea.Cmd {
	return screen.editComment(screen.keptComments[target].body, func(text string) tea.Cmd {
		if text == "" {
			delete(screen.keptComments, target)
			return screen.say("Comment discarded.")
		}
		return screen.askWhereCommentGoes(target, commit, text)
	})
}

// askWhereCommentGoes asks what to do with a comment that was just written. A reply cannot join
// a review, so it is posted at once when no other plugin offers a place for it.
func (screen *diffScreen) askWhereCommentGoes(target CommentTarget, commit, body string) tea.Cmd {
	var addToReview func(CommentTarget, string, string) string
	if target.ReplyTo == 0 {
		addToReview = screen.addToReview
	}
	return screen.askWhere(target, body, commit, addToReview)
}

func draftCommentFor(target CommentTarget, commit, body string) DraftComment {
	return DraftComment{Path: target.Path, Line: target.Line, Side: target.Side, WholeFile: target.WholeFile, Body: body, Commit: commit}
}

func (screen *diffScreen) addToReview(target CommentTarget, commit, body string) string {
	pending := screen.board.reviews.save(screen.pullRequest.URL, draftCommentFor(target, commit, body))
	return fmt.Sprintf("Added to your review (%d pending) · a submits it", pending)
}

func (screen *diffScreen) cursorIsOnNewSide(index int) bool {
	row := screen.rows[index]
	return screen.showsSplit() && !row.isComment() && row.left != row.right && screen.cursorLine() == row.right
}

func (screen *diffScreen) renderDiffRow(index, width int) string {
	file := screen.files[screen.fileCursor]
	row := screen.rows[index]
	switch {
	case row.isComment():
		return ansi.Truncate("  "+row.comment, width, "…")
	case !screen.showsSplit():
		return partOf(file.renderWholeLine(row.left, width), row.part)
	}
	separator := splitSeparator
	if index == screen.diffCursor && screen.cursorIsOnNewSide(index) {
		separator = " " + ui.CursorMarker + " "
	}
	return partOf(file.renderSplitRow(splitRow{row.left, row.right}, width, separator), row.part)
}

func partOf(lines []string, part int) string {
	if part >= len(lines) {
		return ""
	}
	return lines[part]
}

// diffSeparator sits between the file list and the diff. On the cursor row it carries the
// cursor, unless the cursor is on the new side of a side-by-side row. The cursor is always on the
// first part of a wrapped line, so the parts after it never carry the marker.
func (screen *diffScreen) diffSeparator(index int) string {
	if index != screen.diffCursor || index >= len(screen.rows) || screen.cursorIsOnNewSide(index) {
		return splitSeparator
	}
	return " " + ui.CursorMarker + " "
}

func (screen *diffScreen) keepPositionVisible() {
	screen.fileCursor = max(0, min(screen.fileCursor, len(screen.files)-1))
	screen.fileOffset = min(screen.fileOffset, screen.fileCursor)
	screen.fileOffset = max(screen.fileOffset, screen.fileCursor-screen.diffRows()+1)
	screen.rebuildRows()
	screen.diffCursor = max(0, min(screen.diffCursor, screen.diffRowCount()-1))
	for screen.diffCursor > 0 && screen.rows[screen.diffCursor].part > 0 {
		screen.diffCursor--
	}
	// Scroll far enough to show as many parts of the cursor's line as fit.
	lastPart := screen.diffCursor
	for lastPart+1 < len(screen.rows) && lastPart+1 < screen.diffCursor+screen.diffRows() && screen.rows[lastPart+1].part > 0 {
		lastPart++
	}
	screen.diffOffset = min(screen.diffOffset, screen.diffCursor)
	screen.diffOffset = max(screen.diffOffset, lastPart-screen.diffRows()+1, 0)
}

// nextLineRow is the first row after the given one that starts a line, or the given row when
// there is none.
func (screen *diffScreen) nextLineRow(from int) int {
	for index := from + 1; index < len(screen.rows); index++ {
		if screen.rows[index].part == 0 {
			return index
		}
	}
	return from
}

func (screen *diffScreen) previousLineRow(from int) int {
	for index := from - 1; index >= 0; index-- {
		if screen.rows[index].part == 0 {
			return index
		}
	}
	return from
}

// Update ignores messages about other pull requests, because screens are given every message
// that the host does not handle.
func (screen *diffScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	if next != nil {
		screen.keepPositionVisible()
	}
	return next, command
}

// reloadCommentsAfterSubmission fetches the comments again once a review has been submitted,
// because the comments it carried are posted comments from then on.
func (screen *diffScreen) reloadCommentsAfterSubmission() tea.Cmd {
	submissions := screen.board.reviews.submissions(screen.pullRequest.URL)
	if submissions == screen.seenSubmissions {
		return nil
	}
	screen.seenSubmissions = submissions
	return screen.loadComments()
}

func (screen *diffScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case diffLoadedMessage:
		if message.pullRequest.URL != screen.pullRequest.URL || message.load < screen.diffLoad {
			return screen, nil
		}
		if message.err != nil {
			if screen.loading {
				return nil, screen.selection.Run(plugin.Effect{Notice: "Diff failed: " + ui.FirstLine(message.err)})
			}
			screen.refreshing = false
			return screen, screen.say("Diff failed: " + ui.FirstLine(message.err))
		}
		screen.loading, screen.refreshing = false, false
		screen.diffLoad = message.load
		screen.useHeadCommit(message.diff.headCommit)
		screen.replaceFiles(message.diff.files)
	case commentPostedMessage:
		// A comment on the conversation belongs to the description screen.
		if message.url != screen.pullRequest.URL || message.target.Conversation {
			return screen, nil
		}
		if screen.finishPost(message) {
			return screen, nil
		}
		return screen, screen.loadComments()
	case commentsLoadedMessage:
		if message.url != screen.pullRequest.URL || message.load != screen.commentLoads {
			return screen, nil
		}
		if message.err != nil {
			return screen, screen.say("Comments failed to load: " + ui.FirstLine(message.err))
		}
		screen.threads = groupThreads(message.comments)
		screen.dataVersion++
	case leaveConfirmedMessage:
		if message.screen == screen {
			return screen.close()
		}
	case plugin.CommandFinished:
		return screen, tea.Batch(screen.finishOffer(message), screen.reloadCommentsAfterSubmission())
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	case tea.MouseMsg:
		return screen.handleMouse(message)
	}
	return screen, nil
}

// close drops the drawn lines of every file, because the files stay in the board's diff cache
// and the styled lines of each one would stay in memory with them.
func (screen *diffScreen) close() (plugin.Screen, tea.Cmd) {
	for _, file := range screen.files {
		file.drawn.forget()
	}
	return nil, nil
}

// leave closes the screen at once, or asks first when comments would be left pending.
func (screen *diffScreen) leave() (plugin.Screen, tea.Cmd) {
	pending := screen.board.reviews.count(screen.pullRequest.URL)
	if pending == 0 {
		return screen.close()
	}
	noun := "comments are"
	if pending == 1 {
		noun = "comment is"
	}
	return screen, screen.selection.Run(plugin.Effect{
		Confirm: fmt.Sprintf("%d pending %s not submitted. Go back anyway?", pending, noun),
		Then:    func() tea.Msg { return leaveConfirmedMessage{screen: screen} },
	})
}

func (screen *diffScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	screen.drag = nil
	switch key {
	case "esc", "q":
		return screen.leave()
	case "k":
		screen.fileCursor--
		screen.diffCursor, screen.diffOffset = 0, 0
	case "j":
		screen.fileCursor++
		screen.diffCursor, screen.diffOffset = 0, 0
	case "s":
		if len(screen.files) > 0 {
			line := screen.cursorLine()
			screen.toggleLayout()
			screen.rebuildRows()
			screen.diffCursor = screen.rowForLine(line)
		}
	case "left":
		screen.commentOnOldSide = true
	case "right":
		screen.commentOnOldSide = false
	case "c":
		return screen, screen.comment()
	case "up":
		screen.diffCursor = screen.previousLineRow(screen.diffCursor)
	case "down":
		screen.diffCursor = screen.nextLineRow(screen.diffCursor)
	case "pgup", "b":
		screen.diffCursor -= screen.diffRows()
	case "pgdown", " ":
		screen.diffCursor += screen.diffRows()
	case "home":
		screen.diffCursor = 0
	case "end":
		screen.diffCursor = screen.diffRowCount()
	case "o":
		return screen, screen.selection.Run(screen.board.openInBrowser(screen.selection))
	case "v":
		return screen, screen.board.commandToOpenInEditor(screen.selection)
	case "p":
		return screen, screen.selection.Run(plugin.Effect{Screen: screen.board.newDescriptionScreen(screen.selection)})
	default:
		if command, isAction := screen.board.runScreenAction(screen.selection, key); isAction {
			return screen, command
		}
	}
	return screen, nil
}

func (screen *diffScreen) body() []string {
	if screen.loading {
		return []string{ui.DimStyle.Render("Loading diff…")}
	}
	if len(screen.files) == 0 {
		return []string{ui.DimStyle.Render("No changes.")}
	}
	listWidth := screen.fileListWidth()
	diffWidth := screen.diffWidth()
	rowCount := screen.diffRowCount()
	var body []string
	for row := range screen.diffRows() {
		left := strings.Repeat(" ", listWidth)
		if index := screen.fileOffset + row; index < len(screen.files) {
			segments := screen.files[index].listSegments(listWidth)
			if index == screen.fileCursor {
				left = ui.SelectedStyle.Render(ui.Fit(ui.PlainText(segments), listWidth))
			} else {
				left = ui.Fit(ui.StyledText(segments), listWidth)
			}
		}
		right := ""
		if index := screen.diffOffset + row; index < rowCount {
			right = screen.highlightSelected(index, screen.renderDiffRow(index, diffWidth), diffWidth)
		}
		body = append(body, left+screen.diffSeparator(screen.diffOffset+row)+right)
	}
	return body
}

func (screen *diffScreen) Status() string {
	if len(screen.files) == 0 {
		return ""
	}
	return fmt.Sprintf("file %d of %d", screen.fileCursor+1, len(screen.files))
}

func (screen *diffScreen) Help() []string {
	layout := "split"
	if screen.showsSplit() {
		layout = "unified"
	}
	keysAndLabels := []string{"↑/↓", "line", "j/k", "file", "pgup/pgdn", "page", "c", "comment"}
	if screen.showsSplit() {
		keysAndLabels = append(keysAndLabels, "←/→", "side")
	}
	keysAndLabels = append(keysAndLabels, "s", layout, "p", "description", "o", "open", "v", screen.board.editor.Name)
	keysAndLabels = append(keysAndLabels, screen.board.screenActionHelp(screen.selection)...)
	return keysAndLabels
}

// View adopts the size it is drawn at, so that what follows a resize is laid out for it.
func (screen *diffScreen) View(width, height int) string {
	screen.width, screen.height = width, height
	screen.keepPositionVisible()
	pr := screen.pullRequest
	header := headerLabel(pr, screen.selection) + "  " + pr.Title
	if screen.refreshing {
		header += ui.DimStyle.Render("  Refreshing…")
	}
	header += "  " + ui.StyledText(lineCountCellSegments(screen.lineCount))
	if pending := len(screen.board.reviews.drafts(pr.URL)); pending > 0 {
		header += ui.DimStyle.Render(fmt.Sprintf(" · %d pending", pending))
	}
	return strings.Join(append([]string{header}, screen.body()...), "\n")
}
