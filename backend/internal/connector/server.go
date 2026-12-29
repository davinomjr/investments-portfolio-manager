// Package connector serves the MCP endpoint that AI agents use to read the
// owner's data. Every tool is read-only and the server holds no service, so a
// tool cannot reach a write.
package connector

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	serverName          = "investments"
	serverVersion       = "1.0.0"
	toolCheckConnection = "check_connection"
	statusConnected     = "connected"
	dateLayout          = "2006-01-02"
	brtOffsetSeconds    = -3 * 60 * 60
	argsNoneText        = "check_connection takes no arguments"
)

// brt is UTC-3, the offset the rest of the app uses. Brazil has had no DST since 2019.
var brt = time.FixedZone("BRT", brtOffsetSeconds)

// noArgumentsSchema rejects every argument name the client sends.
var noArgumentsSchema = map[string]any{"type": "object", "additionalProperties": false}

// tool is one registered MCP tool. argsText is the fixed sentence returned
// for any argument failure, so the client's own input is never echoed.
type tool struct {
	name     string
	desc     string
	argsText string
	handler  mcp.ToolHandler
}

// New returns the connector's HTTP handler. The clock sets the date the
// connection check reports, and each tools/call writes one line to logger.
func New(now func() time.Time, logger *log.Logger) http.Handler {
	return newHandler(logger, []tool{{
		name:     toolCheckConnection,
		desc:     "Checks that the connector works. Returns the status and today's date in Brazil time. Takes no arguments.",
		argsText: argsNoneText,
		handler:  checkConnection(now),
	}})
}

func newHandler(logger *log.Logger, tools []tool) http.Handler {
	srv := mcp.NewServer(&mcp.Implementation{Name: serverName, Version: serverVersion}, &mcp.ServerOptions{
		// Tools only, with no list-changed notices: the tool set never changes while the process runs.
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	c := newCalls(logger, tools)
	srv.AddReceivingMiddleware(c.middleware)
	for _, t := range tools {
		srv.AddTool(&mcp.Tool{
			Name:        t.name,
			Description: t.desc,
			InputSchema: noArgumentsSchema,
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		}, t.handler)
	}
	// Stateless with JSON responses: each POST stands alone, so no session state is kept between calls.
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
}

type connectionStatus struct {
	Status string `json:"status"`
	Date   string `json:"date"`
}

func checkConnection(now func() time.Time) mcp.ToolHandler {
	return func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		body, err := json.Marshal(connectionStatus{Status: statusConnected, Date: now().In(brt).Format(dateLayout)})
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}}, nil
	}
}
