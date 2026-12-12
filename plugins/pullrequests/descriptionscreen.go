package pullrequests

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

type (
	descriptionLoadedMessage struct {
		pullRequest PullRequest
		description Description
		err         error
	}
	conversationLoadedMessage struct {
		pullRequest PullRequest
		// load numbers the request that this answers, so that a slower answer to an earlier one
		// does not replace a later one.
		load    int
		entries []ConversationEntry
		err     error
	}
	descriptionSavedMessage struct {
		pullRequest PullRequest
		description Description
		err         error
	}
)

func (board *pullRequestBoard) loadDescription(pr PullRequest) tea.Cmd {
	return func() tea.Msg {
		description, err := board.provider.Description(pr)
		return descriptionLoadedMessage{pullRequest: pr, description: description, err: err}
	}
}

func (board *pullRequestBoard) loadConversation(pr PullRequest, load int) tea.Cmd {
	return func() tea.Msg {
		entries, err := board.provider.Conversation(pr)
		return conversationLoadedMessage{pullRequest: pr, load: load, entries: entries, err: err}
	}
}

// updateDescription saves the title and the body. A failure is also put on the board as a notice,
// because the screen that would have told the person about it may have been closed by the time it
// arrives.
func (board *pullRequestBoard) updateDescription(selection plugin.Selection, description Description) tea.Cmd {
	pr := pullRequestOf(selection)
	return func() tea.Msg {
		err := board.provider.SaveDescription(pr, description)
		saved := func() tea.Msg {
			return descriptionSavedMessage{pullRequest: pr, description: description, err: err}
		}
		if err == nil {
			return saved()
		}
		return tea.BatchMsg{selection.Run(plugin.Effect{Notice: "Failed: " + ui.FirstLine(err)}), saved}
	}
}

// descriptionScreen shows a pull request's description as rendered markdown, and lets the title
// and the description be edited together in the user's editor.
type descriptionScreen struct {
	commentOutbox
	width  int
	height int
	// title is the title as loaded or last saved. It is empty until the description has loaded.
	title string
	body  string
	// failedEdit is the text of an edit that could not be saved, which the next edit starts from
	// so that it is not lost. It is empty when there is none.
	failedEdit string
	// descriptionLines is nil until the description has loaded. The conversation is laid out after
	// it in lines, so that the comments can arrive without moving what is being read above them.
	descriptionLines []string
	lines            []string
	// conversation is empty until it has loaded, and is kept while it loads again.
	conversation        []ConversationEntry
	conversationLoaded  bool
	conversationFailure string
	// conversationLoads counts the fetches of the conversation, and only the answer to the latest
	// one is shown.
	conversationLoads int
	// renderedWidth is the width the lines were wrapped for.
	renderedWidth int
	loading       bool
	viewport      ui.Viewport
	mouse         ui.LineMouse
	// selected is the index of the conversation entry that a comment would reply to, or -1 for
	// none. headerLines holds the index in lines of each entry's header, so that selecting an entry
	// can mark it and scroll to it without laying the whole conversation out again.
	selected    int
	headerLines []int
}

func (board *pullRequestBoard) newDescriptionScreen(selection plugin.Selection) *descriptionScreen {
	return &descriptionScreen{
		commentOutbox: newCommentOutbox(board, selection), width: 120, height: 30, loading: true, selected: -1,
	}
}

// loadConversation fetches the conversation, and makes any fetch started before this one stale.
func (screen *descriptionScreen) loadConversation() tea.Cmd {
	screen.conversationLoads++
	return screen.board.loadConversation(screen.pullRequest, screen.conversationLoads)
}

func (screen *descriptionScreen) Init() tea.Cmd {
	return tea.Batch(screen.board.loadDescription(screen.pullRequest), screen.loadConversation())
}

func (screen *descriptionScreen) rows() int {
	return max(screen.height-1, 1)
}

func (screen *descriptionScreen) show(body string) {
	screen.body = body
	screen.descriptionLines = ui.RenderMarkdown(body, screen.width)
	if len(screen.descriptionLines) == 0 {
		screen.descriptionLines = []string{ui.DimStyle.Render("No description.")}
	}
	screen.renderedWidth = screen.width
	screen.layOut()
}

func (screen *descriptionScreen) showConversation(entries []ConversationEntry, err error) {
	screen.conversationFailure = ""
	if err != nil {
		screen.conversationFailure = ui.FirstLine(err)
	} else {
		screen.conversation, screen.conversationLoaded = entries, true
		screen.selected = min(screen.selected, len(entries)-1)
	}
	screen.layOut()
}

func (screen *descriptionScreen) layOut() {
	conversationLines, headers := screen.renderConversation()
	screen.lines = append(slices.Clone(screen.descriptionLines), conversationLines...)
	screen.mouse.Selection.Clear()
	screen.headerLines = nil
	for _, header := range headers {
		screen.headerLines = append(screen.headerLines, len(screen.descriptionLines)+header)
	}
}

// renderConversation lists the comments under a heading that also says when there are none, when
// they are still loading, or when they could not be loaded. It also returns where each entry's
// header is among the lines.
func (screen *descriptionScreen) renderConversation() (lines []string, headers []int) {
	heading := ui.BoldStyle.Render("Comments")
	switch {
	case screen.conversationFailure != "":
		return []string{"", heading, ui.DimStyle.Render("Comments failed to load: " + screen.conversationFailure)}, nil
	case !screen.conversationLoaded:
		return []string{"", heading, ui.DimStyle.Render("Loading comments…")}, nil
	case len(screen.conversation) == 0:
		return []string{"", heading, ui.DimStyle.Render("No comments")}, nil
	}
	lines = []string{"", ui.BoldStyle.Render(fmt.Sprintf("Comments (%d)", len(screen.conversation)))}
	for index, entry := range screen.conversation {
		lines = append(lines, "")
		headers = append(headers, len(lines))
		lines = append(lines, screen.entryHeader(index))
		lines = append(lines, ui.RenderMarkdown(entry.Body, screen.width)...)
	}
	return lines, headers
}

// entryHeader is the entry's header, marked when the entry is selected. Every header leaves room
// for the marker so that selecting does not move the text.
func (screen *descriptionScreen) entryHeader(index int) string {
	marker := "  "
	if index == screen.selected {
		marker = ui.CursorMarker + " "
	}
	return marker + screen.conversation[index].header()
}

// selectEntry moves the selection by one entry, from none to the first and back, and scrolls to it.
func (screen *descriptionScreen) selectEntry(step int) {
	if len(screen.headerLines) == 0 {
		return
	}
	previous := screen.selected
	screen.selected = max(-1, min(previous+step, len(screen.conversation)-1))
	for _, index := range []int{previous, screen.selected} {
		if index >= 0 {
			screen.lines[screen.headerLines[index]] = screen.entryHeader(index)
		}
	}
	if screen.selected >= 0 {
		screen.scrollToEntry(screen.selected)
	}
}

// scrollToEntry shows the whole header of the entry and as much of the rest of it as fits,
// moving the view as little as possible.
func (screen *descriptionScreen) scrollToEntry(index int) {
	header, last := screen.headerLines[index], len(screen.lines)-1
	if index+1 < len(screen.headerLines) {
		last = screen.headerLines[index+1] - 2
	}
	switch {
	case header < screen.viewport.Offset:
		screen.viewport.Offset = header
	case last >= screen.viewport.Offset+screen.rows():
		screen.viewport.Offset = min(header, last-screen.rows()+1)
	}
}

func (entry ConversationEntry) header() string {
	if label := entry.Review.label(); label != "" {
		return authorHeading(entry.Author, entry.Created, label)
	}
	return authorHeading(entry.Author, entry.Created)
}

// label is how a review's state reads next to its author, or "" for a plain comment.
func (state ReviewState) label() string {
	switch state {
	case ReviewStateApproved:
		return "approved"
	case ReviewStateChangesRequested:
		return "requested changes"
	case ReviewStateCommented:
		return "reviewed"
	}
	return ""
}

// edit opens the title and the description in the editor laid out like a commit message, or
// the last edit that could not be saved.
func (screen *descriptionScreen) edit() tea.Cmd {
	text := cmp.Or(screen.failedEdit, formatEditableDescription(Description{Title: screen.title, Body: screen.body}))
	return screen.selection.Run(plugin.Effect{Edit: &plugin.Edit{Text: text, Done: screen.finishEditing}})
}

// formatEditableDescription lays the title and the body out as the editor shows them. It is
// the inverse of parseEditedDescription.
func formatEditableDescription(description Description) string {
	return description.Title + "\n\n" + description.Body
}

// parseEditedDescription reads the first line as the title and the rest as the body.
func parseEditedDescription(text string) Description {
	title, body, _ := strings.Cut(text, "\n")
	return Description{Title: strings.TrimSpace(title), Body: strings.TrimSpace(body)}
}

func (screen *descriptionScreen) finishEditing(edited string) tea.Cmd {
	screen.failedEdit = ""
	description := parseEditedDescription(edited)
	if description.Title == "" {
		return screen.say("A pull request needs a title.")
	}
	if description.Title == screen.title && description.Body == strings.TrimSpace(screen.body) {
		return screen.say("Description unchanged.")
	}
	return tea.Batch(screen.say("Updating description…"), screen.board.updateDescription(screen.selection, description))
}

const conversationCommentQuoteLines = 5

// conversationTarget is where a comment goes and what the editor opens with: a reply to the
// selected entry that quotes the start of it, or an empty comment when none is selected.
func (screen *descriptionScreen) conversationTarget() (target CommentTarget, prefill string) {
	target = CommentTarget{Conversation: true}
	if screen.selected < 0 {
		return target, ""
	}
	entry := screen.conversation[screen.selected]
	target.ReplyAuthor = entry.Author
	var quoted []string
	for _, line := range strings.Split(entry.Body, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" {
			continue
		}
		if len(quoted) == conversationCommentQuoteLines {
			quoted = append(quoted, "> …")
			break
		}
		quoted = append(quoted, "> "+line)
	}
	return target, "@" + entry.Author + "\n\n" + strings.Join(quoted, "\n") + "\n\n"
}

// comment writes a comment on the conversation in the editor, starting from a quote of the
// selected entry or from the text kept from the last try.
func (screen *descriptionScreen) comment() tea.Cmd {
	target, prefill := screen.conversationTarget()
	return screen.editComment(cmp.Or(screen.keptComments[target], prefill), func(text string) tea.Cmd {
		if text == "" || text == strings.TrimSpace(prefill) {
			delete(screen.keptComments, target)
			return screen.say("Comment discarded.")
		}
		return screen.askWhere(target, text, nil)
	})
}

// Update ignores messages about other pull requests, because screens are given every message
// that the host does not handle.
func (screen *descriptionScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.viewport.Clamp(len(screen.lines), screen.rows())
	return next, command
}

func (screen *descriptionScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case descriptionLoadedMessage:
		if message.pullRequest.URL != screen.pullRequest.URL {
			return screen, nil
		}
		screen.loading = false
		if message.err != nil {
			return screen, screen.say("Failed: " + ui.FirstLine(message.err))
		}
		screen.title = message.description.Title
		screen.show(message.description.Body)
	case conversationLoadedMessage:
		if message.pullRequest.URL != screen.pullRequest.URL || message.load != screen.conversationLoads {
			return screen, nil
		}
		screen.showConversation(message.entries, message.err)
	case descriptionSavedMessage:
		if message.pullRequest.URL != screen.pullRequest.URL {
			return screen, nil
		}
		if message.err != nil {
			screen.failedEdit = formatEditableDescription(message.description)
			return screen, screen.say("Failed: " + ui.FirstLine(message.err) + " · press e to edit again")
		}
		screen.failedEdit = ""
		screen.title = message.description.Title
		screen.show(message.description.Body)
		return screen, tea.Batch(
			screen.selection.Run(plugin.Effect{Notice: "Description updated", RefreshRow: screen.selection.Row}),
			screen.loadConversation(),
		)
	case commentPostedMessage:
		if message.url != screen.pullRequest.URL || !message.target.Conversation {
			return screen, nil
		}
		if failure := screen.finishPost(message); failure != "" {
			return screen, screen.say(failure)
		}
		return screen, screen.loadConversation()
	case plugin.CommandFinished:
		return screen, screen.finishOffer(message)
	case tea.MouseMsg:
		return screen, screen.handleMouse(message)
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

// handleMouse scrolls with the wheel, and selects and copies lines with the left button.
func (screen *descriptionScreen) handleMouse(event tea.MouseMsg) tea.Cmd {
	lines := screen.lines
	if screen.loading {
		lines = nil
	}
	if text, copied := screen.mouse.HandleScrolled(event, &screen.viewport, screen.rows(), lines); copied {
		return screen.selection.Run(plugin.Effect{Copy: text})
	}
	return nil
}

func (screen *descriptionScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	screen.mouse.Selection.Clear()
	if screen.viewport.Scroll(key, len(screen.lines), screen.rows()) {
		return screen, nil
	}
	switch key {
	case "esc", "q":
		return nil, nil
	case "j":
		screen.selectEntry(1)
	case "k":
		screen.selectEntry(-1)
	case "c":
		return screen, screen.comment()
	case "e":
		if !screen.loading {
			return screen, screen.edit()
		}
	case "o":
		return screen, screen.selection.Run(screen.board.openInBrowser(screen.selection))
	case "v":
		return screen, screen.board.commandToOpenInEditor(screen.selection)
	default:
		if command, isAction := screen.board.runScreenAction(screen.selection, key); isAction {
			return screen, command
		}
	}
	return screen, nil
}

// View adopts the size it is drawn at, and wraps the markdown again when the width changed.
func (screen *descriptionScreen) View(width, height int) string {
	screen.width, screen.height = width, height
	if !screen.loading && screen.renderedWidth != width {
		if screen.descriptionLines != nil {
			screen.show(screen.body)
		} else {
			screen.renderedWidth = width
			screen.layOut()
		}
	}
	pr := screen.pullRequest
	header := headerLabel(pr, screen.selection) + "  " + cmp.Or(screen.title, pr.Title)
	body := []string{ui.DimStyle.Render("Loading description…")}
	if !screen.loading {
		body = screen.viewport.Visible(screen.lines, screen.rows())
		body = screen.mouse.Selection.Highlighted(body, screen.viewport.Offset, width)
	}
	return strings.Join(append([]string{header}, body...), "\n")
}

func (screen *descriptionScreen) Status() string {
	return screen.viewport.Position(len(screen.lines), screen.rows())
}

func (screen *descriptionScreen) Help() []string {
	commentLabel := "comment"
	if screen.selected >= 0 {
		commentLabel = "reply"
	}
	keysAndLabels := []string{"j/k", "comment", "↑/↓", "scroll", "pgup/pgdn", "page", "c", commentLabel, "e", "edit", "o", "open", "v", screen.board.editor.Name}
	return append(keysAndLabels, screen.board.screenActionHelp(screen.selection)...)
}
