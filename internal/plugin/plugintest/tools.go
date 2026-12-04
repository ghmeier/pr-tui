package plugintest

import (
	"context"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FreeAddress is a loopback address with a port that nothing listens on, for a test's [mcp]
// address.
func FreeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

// RunProgram runs the model in a real program that has no terminal, as the update loop that calls
// to the tools reach, and stops it when the test ends. The program starts the model's boards
// itself, so a test waits for what it needs to have loaded instead of settling commands. The
// returned program takes messages with Send.
func RunProgram(t *testing.T, model tea.Model) *tea.Program {
	t.Helper()
	program := tea.NewProgram(model, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		program.Run()
	}()
	t.Cleanup(func() {
		program.Quit()
		<-finished
	})
	return program
}

// ObservedModel is a model with a copy of the last screen it drew, which a test can read while a
// program runs it on another goroutine.
type ObservedModel struct {
	tea.Model
	screen atomic.Value
}

// Observe wraps the model so that its screen can be read with Screen.
func Observe(model tea.Model) *ObservedModel { return &ObservedModel{Model: model} }

func (observed *ObservedModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	_, command := observed.Model.Update(message)
	observed.screen.Store(ansi.Strip(observed.Model.View()))
	return observed, command
}

// Screen is the last screen drawn, without styling.
func (observed *ObservedModel) Screen() string {
	screen, _ := observed.screen.Load().(string)
	return screen
}

// WaitForScreen waits until the screen shows the text.
func (observed *ObservedModel) WaitForScreen(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(observed.Screen(), text) {
		if time.Now().After(deadline) {
			t.Fatalf("the screen never showed %q:\n%s", text, observed.Screen())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// ToolClient calls a model's tools through its MCP server.
type ToolClient struct {
	session *mcp.ClientSession
}

// ServeTools serves the model's tools, runs the model, and connects a client to the URL the host
// reports. The host's configuration must set [mcp] address, such as to FreeAddress.
func ServeTools(t *testing.T, url string, model interface {
	tea.Model
	ServeTools() func()
}) *ToolClient {
	t.Helper()
	t.Cleanup(model.ServeTools())
	RunProgram(t, model)
	return ConnectTools(t, url)
}

// ConnectTools connects a client to the tool server at the URL the host reports, for a test that
// runs the program and serves the tools itself.
func ConnectTools(t *testing.T, url string) *ToolClient {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: url}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return &ToolClient{session: session}
}

// Tools lists the tools the server offers.
func (client *ToolClient) Tools(t *testing.T) []*mcp.Tool {
	t.Helper()
	listed, err := client.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return listed.Tools
}

// Call calls the tool and returns the text it answered with, and whether the call failed.
func (client *ToolClient) Call(t *testing.T, name string, arguments any) (text string, failed bool) {
	t.Helper()
	result, err := client.session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatal(err)
	}
	return result.Content[0].(*mcp.TextContent).Text, result.IsError
}
