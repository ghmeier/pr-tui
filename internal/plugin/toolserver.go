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

// A web page in a browser can reach a loopback server through a name that resolves to this machine,
// so the Host and Origin headers are checked.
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

func inputSchemaOf(tool Tool) (*jsonschema.Schema, error) {
	if tool.Input == nil {
		return jsonschema.For[struct{}](nil)
	}
	return jsonschema.ForType(reflect.TypeOf(tool.Input), nil)
}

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
