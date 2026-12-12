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

type Tool struct {
	Name        string
	Description string
	Input       any
	ReadOnly    bool
	Run         func(call ToolCall) ToolResult
}

type ToolCall struct {
	Arguments any
	Rows      func(boardName string) []ToolRow
}

type ToolRow struct {
	Row   Row
	Cells map[string]string
}

type ToolResult struct {
	Value   any
	Command func() (any, error)
	Refresh bool
	After   tea.Cmd
}

func ToolError(err error) ToolResult {
	return ToolResult{Command: func() (any, error) { return nil, err }}
}

func (host *Host) AddTool(tool Tool) {
	host.tools = append(host.tools, pendingTool{plugin: host.current, tool: tool})
}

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

func (host *Host) ToolServerURL() string {
	if host.file.MCP.Address == "" {
		return ""
	}
	return "http://" + host.file.MCP.Address + toolServerPath
}

const toolServerPath = "/mcp"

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

type toolHub struct {
	address  string
	tools    []Tool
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
	reply     chan toolReply
}

type toolReply struct {
	value any
	err   error
}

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

type toolCallsMessage struct{ requests []*toolRequest }

type toolFinishedMessage struct {
	request *toolRequest
	value   any
	err     error
	reload  []int
	after   tea.Cmd
}

func (m *Model) listenForToolCalls() tea.Cmd {
	hub := m.tools
	return func() tea.Msg { return toolCallsMessage{requests: hub.requests.receive()} }
}

func (m *Model) runToolCalls(message toolCallsMessage) tea.Cmd {
	commands := []tea.Cmd{m.listenForToolCalls()}
	for _, request := range message.requests {
		commands = append(commands, m.runToolCall(request))
	}
	return tea.Batch(commands...)
}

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
