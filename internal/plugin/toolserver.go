package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ghmeier/pr-tui/internal/config"
)

// Shutdown tells the plugins that the program is quitting, so that they stop work that would
// otherwise outlive it. Call it once the interface has ended.
func (m *Model) Shutdown() {
	for _, shutdown := range m.shutdowns {
		shutdown()
	}
}

// ServeTools serves the registered tools over streamable HTTP at the configured [mcp] address, and
// returns the function that stops the server. It serves nothing when no address is set or no
// plugin added a tool. When the address cannot be bound, the program still runs: the status line
// says that the tools are not served and why. It must be called before the program starts.
func (m *Model) ServeTools() (stop func()) {
	stop = func() {}
	address := m.tools.address
	if address == "" || len(m.tools.tools) == 0 {
		return stop
	}
	handler, err := m.toolHandler(address)
	if err != nil {
		m.toolNotice = "Tools are not served: " + err.Error()
		return stop
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		m.toolNotice = toolsNotServedNotice(address, err)
		return stop
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	m.serving = true
	go server.Serve(listener)
	return func() { server.Close() }
}

func toolsNotServedNotice(address string, err error) string {
	if errors.Is(err, syscall.EADDRINUSE) {
		return "Tools are not served: " + address + " is already in use"
	}
	return "Tools are not served: " + err.Error()
}

// toolHandler is the MCP server at /mcp. It answers only requests that were addressed to the
// given host and port and that do not come from a web page on another site, which is what keeps a
// page in a browser from reaching the tools through a name that resolves to this machine.
func (m *Model) toolHandler(allowedHost string) (http.Handler, error) {
	server := mcp.NewServer(&mcp.Implementation{Name: "prs"}, nil)
	for _, tool := range m.tools.tools {
		schema, err := inputSchemaOf(tool)
		if err != nil {
			return nil, fmt.Errorf("tool %q: %w", tool.Name, err)
		}
		listed := &mcp.Tool{Name: tool.Name, Description: tool.Description, InputSchema: schema}
		if tool.ReadOnly {
			listed.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
		}
		server.AddTool(listed, m.tools.handlerFor(tool))
	}
	streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	mux := http.NewServeMux()
	mux.Handle(toolServerPath, streamable)
	return loopbackOnly(allowedHost, mux), nil
}

// loopbackOnly rejects a request whose Host header is not the allowed one, and one that has an
// Origin that is not on this machine.
func loopbackOnly(allowedHost string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if !strings.EqualFold(request.Host, allowedHost) {
			http.Error(response, "unexpected Host header", http.StatusForbidden)
			return
		}
		if origin := request.Header.Get("Origin"); origin != "" && !loopbackOrigin(origin) {
			http.Error(response, "unexpected Origin header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(response, request)
	})
}

func loopbackOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	return err == nil && config.IsLoopbackHost(parsed.Hostname())
}

// inputSchemaOf describes the arguments of the tool. A tool without an Input takes none.
func inputSchemaOf(tool Tool) (*jsonschema.Schema, error) {
	if tool.Input == nil {
		return jsonschema.For[struct{}](nil)
	}
	return jsonschema.ForType(reflect.TypeOf(tool.Input), nil)
}

// handlerFor decodes a call's arguments into a new value of the tool's Input type, hands the call
// to the update loop, and returns what comes back as JSON text. A failure of either step is a
// failed tool call that the agent can read, not a failure of the protocol.
func (hub *toolHub) handlerFor(tool Tool) mcp.ToolHandler {
	return func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		arguments, err := decodeArguments(tool.Input, request.Params.Arguments)
		if err != nil {
			return failedCall(err), nil
		}
		value, err := hub.call(ctx, tool, arguments)
		if err != nil {
			return failedCall(err), nil
		}
		text, err := json.Marshal(value)
		if err != nil {
			return failedCall(fmt.Errorf("the result cannot be written as JSON: %w", err)), nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}}, nil
	}
}

func failedCall(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
}

// decodeArguments fills a new value of the input's type, which is the struct itself and not a
// pointer to it.
func decodeArguments(input any, raw json.RawMessage) (any, error) {
	if input == nil {
		return nil, nil
	}
	target := reflect.New(reflect.TypeOf(input))
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, target.Interface()); err != nil {
			return nil, fmt.Errorf("the arguments do not match the tool's input: %w", err)
		}
	}
	return target.Elem().Interface(), nil
}
