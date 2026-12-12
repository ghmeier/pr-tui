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

func FreeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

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

type ObservedModel struct {
	tea.Model
	screen atomic.Value
}

func Observe(model tea.Model) *ObservedModel { return &ObservedModel{Model: model} }

func (observed *ObservedModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	_, command := observed.Model.Update(message)
	observed.screen.Store(ansi.Strip(observed.Model.View()))
	return observed, command
}

func (observed *ObservedModel) Screen() string {
	screen, _ := observed.screen.Load().(string)
	return screen
}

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

type ToolClient struct {
	session *mcp.ClientSession
}

func ServeTools(t *testing.T, url string, model interface {
	tea.Model
	ServeTools() func()
}) *ToolClient {
	t.Helper()
	t.Cleanup(model.ServeTools())
	RunProgram(t, model)
	return ConnectTools(t, url)
}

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

func (client *ToolClient) Tools(t *testing.T) []*mcp.Tool {
	t.Helper()
	listed, err := client.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return listed.Tools
}

func (client *ToolClient) Call(t *testing.T, name string, arguments any) (text string, failed bool) {
	t.Helper()
	result, err := client.session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatal(err)
	}
	return result.Content[0].(*mcp.TextContent).Text, result.IsError
}
