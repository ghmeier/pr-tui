package plugin

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/ui"
)

// Tool is something an agent can call through prs's MCP server.
type Tool struct {
	Name        string
	Description string
	// Input is a zero value of the struct the arguments decode into; its fields and their
	// jsonschema tags describe the input. A tool without arguments leaves it nil.
	Input any
	// ReadOnly says the tool only reads, and changes nothing.
	ReadOnly bool
	// Run reads the boards on the update loop and returns quickly. Slow work, such as a gh call,
	// goes in the result's Command, which runs on a background goroutine.
	Run func(call ToolCall) ToolResult
}

// ToolCall is one call of a tool.
type ToolCall struct {
	// Arguments is the decoded Input, as a value of the type Input has.
	Arguments any
	// Rows lists a board's loaded rows, each with the text of every column's cell as the table
	// draws it, so a tool reports other plugins' columns without knowing them. It returns nothing
	// for a name no board has. It may only be called while Run runs, because it reads what the
	// update loop owns.
	Rows func(boardName string) []ToolRow
}

// ToolRow is a loaded row of a board and what its columns show for it.
type ToolRow struct {
	Row Row
	// Cells is the plain text of each cell, by column header. A column drawn within another
	// column is also in its host's cell, as the table draws it.
	Cells map[string]string
}

// ToolResult is what a tool call returns.
type ToolResult struct {
	// Value is returned as JSON when there is no Command.
	Value any
	// Command runs on a background goroutine, and its value is returned as JSON. Its error
	// reaches the caller as a failed call.
	Command func() (any, error)
	// Refresh reloads the boards that Run read rows from after Command succeeds, or at once when
	// there is no Command, as Effect.Refresh does.
	Refresh bool
	// After, when set, is a command the host starts once Command has succeeded, or at once when
	// there is no Command, such as Host.PollFeed to pick up the event the call caused.
	After tea.Cmd
}

// ToolError is the result of a call that failed, which the caller sees as an error message.
func ToolError(err error) ToolResult {
	return ToolResult{Command: func() (any, error) { return nil, err }}
}

// AddTool offers a tool to agents, through the MCP server that [mcp] address switches on.
func (host *Host) AddTool(tool Tool) {
	host.tools = append(host.tools, pendingTool{plugin: host.current, tool: tool})
}

// ToolIsReadOnly says whether a tool registered under the name only reads. An unknown name is not
// read-only. It reads only what setup registered, so it is safe anywhere after setup.
func (host *Host) ToolIsReadOnly(name string) bool {
	for _, added := range host.tools {
		if added.tool.Name == name {
			return added.tool.ReadOnly
		}
	}
	return false
}

type pendingTool struct {
	plugin string
	tool   Tool
}

// ToolServerURL is where the tools are served, or empty when [mcp] address is not set. It does
// not say whether the server could start.
func (host *Host) ToolServerURL() string {
	if host.file.MCP.Address == "" {
		return ""
	}
	return "http://" + host.file.MCP.Address + toolServerPath
}

const toolServerPath = "/mcp"

// validateTools checks what AddTool received, which cannot fail where it is called.
func (host *Host) validateTools() error {
	var names []string
	for _, added := range host.tools {
		switch {
		case added.tool.Name == "":
			return fmt.Errorf("plugin %q registers a tool without a name", added.plugin)
		case added.tool.Run == nil:
			return fmt.Errorf("plugin %q registers tool %q without a Run function", added.plugin, added.tool.Name)
		case slices.Contains(names, added.tool.Name):
			return fmt.Errorf("plugin %q registers a tool named %q, which another tool already has", added.plugin, added.tool.Name)
		}
		if input := added.tool.Input; input != nil && reflect.TypeOf(input).Kind() != reflect.Struct {
			return fmt.Errorf("plugin %q registers tool %q whose Input is not a struct value", added.plugin, added.tool.Name)
		}
		names = append(names, added.tool.Name)
	}
	return nil
}

// toolHub carries calls from the server's goroutines to the update loop, the way eventHub carries
// published events, through an inbox.
type toolHub struct {
	address string
	tools   []Tool
	// requests holds the calls that the update loop has not started yet.
	requests *inbox[*toolRequest]
}

func newToolHub(host *Host) *toolHub {
	tools := make([]Tool, len(host.tools))
	for index, added := range host.tools {
		tools[index] = added.tool
	}
	return &toolHub{address: host.file.MCP.Address, tools: tools, requests: newInbox[*toolRequest]()}
}

type toolRequest struct {
	context   context.Context
	tool      Tool
	arguments any
	// reply has room for the one answer, so the update loop never waits for a caller that left.
	reply chan toolReply
}

type toolReply struct {
	value any
	err   error
}

// call queues the tool call for the update loop and waits for its answer, or for the caller to
// give up.
func (hub *toolHub) call(ctx context.Context, tool Tool, arguments any) (any, error) {
	request := &toolRequest{context: ctx, tool: tool, arguments: arguments, reply: make(chan toolReply, 1)}
	hub.requests.send(request)
	select {
	case reply := <-request.reply:
		return reply.value, reply.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// toolCallsMessage carries the calls that were queued since the model last listened.
type toolCallsMessage struct{ requests []*toolRequest }

// toolFinishedMessage carries the outcome of a tool's Command back to the update loop.
type toolFinishedMessage struct {
	request *toolRequest
	value   any
	err     error
	// reload are the boards to reload, when the call asked for it and succeeded.
	reload []int
	// after is the command to start, when the call succeeded.
	after tea.Cmd
}

// listenForToolCalls waits until a call is queued and returns everything queued by then. The model
// starts a new one each time it handles the message, so exactly one is waiting.
func (m *Model) listenForToolCalls() tea.Cmd {
	hub := m.tools
	return func() tea.Msg { return toolCallsMessage{requests: hub.requests.receive()} }
}

// runToolCalls starts each queued call and listens for the next.
func (m *Model) runToolCalls(message toolCallsMessage) tea.Cmd {
	commands := []tea.Cmd{m.listenForToolCalls()}
	for _, request := range message.requests {
		commands = append(commands, m.runToolCall(request))
	}
	return tea.Batch(commands...)
}

// runToolCall runs the tool on the update loop. A call whose caller already left is dropped, so
// that an abandoned request does not change anything.
func (m *Model) runToolCall(request *toolRequest) tea.Cmd {
	if request.context.Err() != nil {
		return nil
	}
	var read []int
	result := request.tool.Run(ToolCall{
		Arguments: request.arguments,
		Rows: func(boardName string) []ToolRow {
			index, found := m.boardIndexOf(boardName)
			if !found {
				return nil
			}
			if !slices.Contains(read, index) {
				read = append(read, index)
			}
			return m.toolRows(index)
		},
	})
	var reload []int
	if result.Refresh {
		reload = read
	}
	if result.Command == nil {
		request.reply <- toolReply{value: result.Value}
		return tea.Batch(m.reloadBoards(reload), result.After)
	}
	command := result.Command
	return func() tea.Msg {
		value, err := command()
		if err != nil {
			return toolFinishedMessage{request: request, err: err}
		}
		return toolFinishedMessage{request: request, value: value, reload: reload, after: result.After}
	}
}

func (m *Model) finishToolCall(message toolFinishedMessage) tea.Cmd {
	message.request.reply <- toolReply{value: message.value, err: message.err}
	return tea.Batch(m.reloadBoards(message.reload), message.after)
}

func (m *Model) reloadBoards(indexes []int) tea.Cmd {
	commands := make([]tea.Cmd, len(indexes))
	for position, index := range indexes {
		commands[position] = m.requestLoad(index)
	}
	return tea.Batch(commands...)
}

func (m *Model) boardIndexOf(name string) (int, bool) {
	index := slices.IndexFunc(m.boards, func(board *boardState) bool { return board.spec.Name == name })
	return index, index >= 0
}

// toolRows lists every loaded row of the board, whether or not the filters show it, in the order
// the board shows them. A board that has not loaded in this run lists none, because rows restored
// from the last run may no longer be what the source says, and an agent acts on what it reads.
func (m *Model) toolRows(index int) []ToolRow {
	board := m.boards[index]
	if board.loadedAt.IsZero() {
		return nil
	}
	rows := make([]ToolRow, len(board.rows))
	for position, row := range board.rows {
		cells := make(map[string]string, len(board.spec.Columns))
		for columnIndex, column := range board.spec.Columns {
			var segments []ui.Segment
			if column.Within == "" {
				segments = joinedCell(board.spec.Columns, columnIndex, row, func(joinedIndex int) any {
					return board.data[joinedIndex][row.Key()]
				})
			} else {
				segments = column.Cell(row, board.data[columnIndex][row.Key()])
			}
			cells[column.Header] = strings.TrimSpace(ui.PlainText(segments))
		}
		rows[position] = ToolRow{Row: row, Cells: cells}
	}
	return rows
}
