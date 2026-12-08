package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// toolsHost is a host with the tools and the board, and the address the tools are served on when
// the test sets one.
func toolsHost(t *testing.T, address string, board Board, tools ...Tool) *Host {
	t.Helper()
	plugin := fakePlugin{name: "fake", setup: func(host *Host) error {
		host.AddBoard(board)
		for _, tool := range tools {
			host.AddTool(tool)
		}
		return nil
	}}
	text := "plugins = [\"fake\"]\n"
	if address != "" {
		text += fmt.Sprintf("[mcp]\naddress = %q\n", address)
	}
	host, err := buildHost(t, text, plugin)
	if err != nil {
		t.Fatal(err)
	}
	return host
}

// servedTools serves the tools of a fake board on a free address and returns a client connected to
// them, with the address.
func servedTools(t *testing.T, board Board, tools ...Tool) (*plugintest.ToolClient, string) {
	t.Helper()
	address := plugintest.FreeAddress(t)
	host := toolsHost(t, address, board, tools...)
	return plugintest.ServeTools(t, host.ToolServerURL(), host.Model()), address
}

func eventually(t *testing.T, description string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func valueTool(name string, value any) Tool {
	return Tool{Name: name, Description: "returns a value", Run: func(ToolCall) ToolResult { return ToolResult{Value: value} }}
}

func TestToolCalledThroughTheServerReturnsItsValueAsJSON(t *testing.T) {
	session, _ := servedTools(t, groceryBoard(newRowSource()), valueTool("greet", map[string]string{"greeting": "hello"}))

	text, failed := session.Call(t, "greet", nil)

	if failed || text != `{"greeting":"hello"}` {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}

func TestToolListsItsNameAndTheInputSchemaOfItsInputType(t *testing.T) {
	type input struct {
		Fruit string `json:"fruit" jsonschema:"which fruit to describe"`
	}
	tool := Tool{Name: "describe", Description: "describes a fruit", Input: input{}, Run: func(ToolCall) ToolResult { return ToolResult{} }}
	session, _ := servedTools(t, groceryBoard(newRowSource()), tool)

	listed := session.Tools(t)

	if len(listed) != 1 || listed[0].Name != tool.Name {
		t.Fatalf("tools = %+v", listed)
	}
	schema, _ := json.Marshal(listed[0].InputSchema)
	if !strings.Contains(string(schema), "which fruit to describe") {
		t.Fatalf("schema = %s", schema)
	}
}

func TestToolServedAsReadOnlyOnlyWhenItSaysSo(t *testing.T) {
	reading := valueTool("look", "seen")
	reading.ReadOnly = true
	session, _ := servedTools(t, groceryBoard(newRowSource()), reading, valueTool("change", "done"))

	hints := map[string]bool{}
	for _, listed := range session.Tools(t) {
		hints[listed.Name] = listed.Annotations != nil && listed.Annotations.ReadOnlyHint
	}

	if !hints[reading.Name] || hints["change"] || len(hints) != 2 {
		t.Fatalf("read-only hints = %v", hints)
	}
}

func TestToolIsReadOnlyOnlyForARegisteredToolThatSaysSo(t *testing.T) {
	reading := valueTool("look", "seen")
	reading.ReadOnly = true
	host := toolsHost(t, "", groceryBoard(newRowSource()), reading, valueTool("change", "done"))

	if !host.ToolIsReadOnly(reading.Name) || host.ToolIsReadOnly("change") || host.ToolIsReadOnly("unknown") {
		t.Fatal("expected only the tool marked ReadOnly to be read-only")
	}
}

func TestToolArgumentsDecodeIntoAValueOfTheInputType(t *testing.T) {
	type input struct {
		Fruit string `json:"fruit"`
		Count int    `json:"count"`
	}
	want := input{Fruit: "apple", Count: 3}
	tool := Tool{Name: "echo", Input: input{}, Run: func(call ToolCall) ToolResult {
		return ToolResult{Value: call.Arguments.(input)}
	}}
	session, _ := servedTools(t, groceryBoard(newRowSource()), tool)

	text, failed := session.Call(t, "echo", want)

	var got input
	if err := json.Unmarshal([]byte(text), &got); err != nil || failed || got != want {
		t.Fatalf("text = %q, failed = %v, err = %v", text, failed, err)
	}
}

func TestToolArgumentsOfTheWrongTypeAreAToolErrorAndNotAProtocolError(t *testing.T) {
	type input struct {
		Count int `json:"count"`
	}
	tool := Tool{Name: "count", Input: input{}, Run: func(ToolCall) ToolResult { return ToolResult{Value: "ran"} }}
	session, _ := servedTools(t, groceryBoard(newRowSource()), tool)

	text, failed := session.Call(t, "count", map[string]any{"count": "many"})

	if !failed || text == "ran" {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}

func TestToolCommandRunsOffTheUpdateLoopAndItsValueIsReturned(t *testing.T) {
	tool := Tool{Name: "slow", Run: func(ToolCall) ToolResult {
		return ToolResult{Command: func() (any, error) { return "done", nil }}
	}}
	session, _ := servedTools(t, groceryBoard(newRowSource()), tool)

	text, failed := session.Call(t, "slow", nil)

	if failed || text != `"done"` {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}

func TestToolCommandErrorComesBackAsAToolError(t *testing.T) {
	tool := Tool{Name: "failing", Run: func(ToolCall) ToolResult {
		return ToolError(errors.New("no such pull request"))
	}}
	session, _ := servedTools(t, groceryBoard(newRowSource()), tool)

	text, failed := session.Call(t, "failing", nil)

	if !failed || text != "no such pull request" {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}

func TestToolWithRefreshReloadsTheBoardItReadAfterItsCommandSucceeds(t *testing.T) {
	source := newRowSource(groceries()...)
	tool := Tool{Name: "change", Run: func(call ToolCall) ToolResult {
		call.Rows("groceries")
		return ToolResult{Refresh: true, Command: func() (any, error) { return "changed", nil }}
	}}
	session, _ := servedTools(t, groceryBoard(source), tool)
	eventually(t, "the first load", func() bool { return source.loadCount() == 1 })

	session.Call(t, "change", nil)

	eventually(t, "the reload", func() bool { return source.loadCount() == 2 })
}

func TestToolWithRefreshDoesNotReloadTheBoardWhenItsCommandFails(t *testing.T) {
	source := newRowSource(groceries()...)
	tool := Tool{Name: "change", Run: func(call ToolCall) ToolResult {
		call.Rows("groceries")
		return ToolResult{Refresh: true, Command: func() (any, error) { return nil, errors.New("refused") }}
	}}
	session, _ := servedTools(t, groceryBoard(source), tool)
	eventually(t, "the first load", func() bool { return source.loadCount() == 1 })

	session.Call(t, "change", nil)
	session.Call(t, "change", nil)

	if loads := source.loadCount(); loads != 1 {
		t.Fatalf("loads = %d, expected the one load of the start", loads)
	}
}

func TestToolRowsGiveEveryLoadedRowWithItsCellsAsTheTableDrawsThem(t *testing.T) {
	apple, broccoli, cherry := fruit("apple-key", "apple"), vegetable("broccoli-key", "broccoli"), fruit("cherry-key", "cherry")
	board := groceryBoard(newRowSource(apple, broccoli, cherry))
	board.Columns = append(board.Columns,
		stockColumn(func(rows []Row) []Fetch {
			return []Fetch{func() (map[string]any, error) {
				values := map[string]any{}
				for _, row := range rows {
					values[row.Key()] = "in stock: " + row.(fakeRow).name
				}
				return values, nil
			}}
		}),
		Column{Header: "Mark", Within: "Name", Cell: func(row Row, _ any) []ui.Segment { return plainCell("*") }},
	)
	board.Facets = []Facet{{Title: "Groups", Options: []FacetOption{{Value: "vegetable", Label: "vegetable"}}, Value: func(row Row) string { return row.(fakeRow).group }, Single: true}}
	tool := Tool{Name: "rows", Run: func(call ToolCall) ToolResult {
		listed := map[string]map[string]string{}
		for _, row := range call.Rows("groceries") {
			listed[row.Row.Key()] = row.Cells
		}
		return ToolResult{Value: listed}
	}}
	session, _ := servedTools(t, board, tool)

	var listed map[string]map[string]string
	eventually(t, "the stock column", func() bool {
		text, _ := session.Call(t, "rows", nil)
		listed = nil
		json.Unmarshal([]byte(text), &listed)
		return listed[cherry.key]["Stock"] == "in stock: "+cherry.name
	})

	if len(listed) != 3 {
		t.Fatalf("listed %d rows, expected all 3 including the ones the facet hides", len(listed))
	}
	expected := map[string]string{"Name": apple.name + " *", "Group": apple.group, "Stock": "in stock: " + apple.name, "Mark": "*"}
	for header, text := range expected {
		if listed[apple.key][header] != text {
			t.Fatalf("cells of %s = %v, expected %q under %q", apple.name, listed[apple.key], text, header)
		}
	}
}

func TestToolRowsOfABoardThatDoesNotExistAreEmpty(t *testing.T) {
	tool := Tool{Name: "rows", Run: func(call ToolCall) ToolResult {
		return ToolResult{Value: len(call.Rows("no-such-board"))}
	}}
	session, _ := servedTools(t, groceryBoard(newRowSource()), tool)

	text, _ := session.Call(t, "rows", nil)

	if text != "0" {
		t.Fatalf("text = %q", text)
	}
}

// postInitialize sends a request to the server with the given headers, which is enough to see
// whether it is let through.
func postInitialize(t *testing.T, address string, header http.Header, host string) int {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
	request, err := http.NewRequest(http.MethodPost, "http://"+address+toolServerPath, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	for name, values := range header {
		request.Header[name] = values
	}
	if host != "" {
		request.Host = host
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	return response.StatusCode
}

func TestServerRejectsARequestAddressedToAnotherHost(t *testing.T) {
	_, address := servedTools(t, groceryBoard(newRowSource()), valueTool("greet", "hello"))

	status := postInitialize(t, address, nil, "attacker.example:"+strings.Split(address, ":")[1])

	if status != http.StatusForbidden {
		t.Fatalf("status = %d", status)
	}
}

func TestServerRejectsARequestFromAnotherOrigin(t *testing.T) {
	_, address := servedTools(t, groceryBoard(newRowSource()), valueTool("greet", "hello"))

	status := postInitialize(t, address, http.Header{"Origin": {"https://attacker.example"}}, "")

	if status != http.StatusForbidden {
		t.Fatalf("status = %d", status)
	}
}

func TestServerAcceptsARequestWithNoOriginOrALoopbackOrigin(t *testing.T) {
	_, address := servedTools(t, groceryBoard(newRowSource()), valueTool("greet", "hello"))

	for _, header := range []http.Header{nil, {"Origin": {"http://localhost:3000"}}} {
		if status := postInitialize(t, address, header, ""); status != http.StatusOK {
			t.Fatalf("status = %d for %v", status, header)
		}
	}
}

func TestServerIsNotStartedWithoutAnAddress(t *testing.T) {
	model := toolsHost(t, "", groceryBoard(newRowSource()), valueTool("greet", "hello")).Model()

	stop := model.ServeTools()
	defer stop()

	if model.serving || model.toolNotice != "" {
		t.Fatalf("serving = %v, notice = %q", model.serving, model.toolNotice)
	}
}

func TestServerIsNotStartedWhenNoPluginAddedATool(t *testing.T) {
	address := plugintest.FreeAddress(t)
	model := toolsHost(t, address, groceryBoard(newRowSource())).Model()

	stop := model.ServeTools()
	defer stop()

	if _, err := net.DialTimeout("tcp", address, time.Second); err == nil || model.serving {
		t.Fatalf("something listens on %s: serving = %v, err = %v", address, model.serving, err)
	}
}

func TestStatusLineSaysWhyTheToolsAreNotServedWhenTheAddressIsInUse(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	address := occupied.Addr().String()
	model := toolsHost(t, address, groceryBoard(newRowSource(groceries()...)), valueTool("greet", "hello")).Model()
	plugintest.Start(t, model)

	stop := model.ServeTools()
	defer stop()

	status := lines(model)[len(lines(model))-2]
	if model.serving || !strings.Contains(status, "Tools are not served") || !strings.Contains(status, address) {
		t.Fatalf("serving = %v, status = %q", model.serving, status)
	}
}

func TestToolServerURLNamesTheConfiguredAddressOnlyWhenOneIsSet(t *testing.T) {
	address := "127.0.0.1:7341"

	with := toolsHost(t, address, groceryBoard(newRowSource()))
	without := toolsHost(t, "", groceryBoard(newRowSource()))

	if with.ToolServerURL() != "http://"+address+"/mcp" || without.ToolServerURL() != "" {
		t.Fatalf("urls = %q and %q", with.ToolServerURL(), without.ToolServerURL())
	}
}

func TestHostRejectsTwoToolsWithTheSameName(t *testing.T) {
	plugin := fakePlugin{name: "fake", setup: func(host *Host) error {
		host.AddTool(valueTool("greet", "hello"))
		host.AddTool(valueTool("greet", "hi"))
		return nil
	}}

	_, err := buildHost(t, "plugins = [\"fake\"]\n", plugin)

	if err == nil || !strings.Contains(err.Error(), `"greet"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestToolAfterCommandRunsOnlyWhenTheToolCommandSucceeded(t *testing.T) {
	started := make(chan string, 2)
	toolWith := func(name string, err error) Tool {
		return Tool{Name: name, Run: func(ToolCall) ToolResult {
			return ToolResult{
				Command: func() (any, error) { return "done", err },
				After:   func() tea.Msg { started <- name; return nil },
			}
		}}
	}
	session, _ := servedTools(t, groceryBoard(newRowSource()), toolWith("fails", errors.New("refused")), toolWith("succeeds", nil))

	session.Call(t, "fails", nil)
	session.Call(t, "succeeds", nil)

	select {
	case name := <-started:
		if name != "succeeds" {
			t.Fatalf("the command after %q ran", name)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the command after a successful tool did not run")
	}
}
