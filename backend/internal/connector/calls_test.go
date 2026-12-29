package connector

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	marker              = "MARKER_TEXT"
	failToolName        = "fail_tool"
	panicToolName       = "panic_tool"
	errorResultToolName = "error_result_tool"
	logPattern          = `^mcp call tool=([a-z_]+) outcome=([a-z_]+) duration_ms=[0-9]+ result_bytes=[0-9]+$`
	unknownName         = "unknown"
)

var logLine = regexp.MustCompile(logPattern)

// testTools adds a tool that returns an error and one that panics, both carrying the marker.
func testTools(now func() time.Time) []tool {
	return []tool{
		{
			name:     toolCheckConnection,
			desc:     "Checks the connection.",
			argsText: argsNoneText,
			handler:  checkConnection(now),
		},
		{
			name:     failToolName,
			desc:     "Always returns an error.",
			argsText: failToolName + " takes no arguments",
			handler: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return nil, errors.New(marker + " failed")
			},
		},
		{
			name:     panicToolName,
			desc:     "Always panics.",
			argsText: panicToolName + " takes no arguments",
			handler: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				panic(marker)
			},
		},
		{
			name:     errorResultToolName,
			desc:     "Returns an error result.",
			argsText: errorResultToolName + " takes no arguments",
			handler: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return failure(marker), nil
			},
		},
	}
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("got %d content items, want 1", len(res.Content))
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content is %T, want text", res.Content[0])
	}
	return text.Text
}

func TestCallsFailWithFixedTextAndOneLine(t *testing.T) {
	logs := &lockedBuffer{}
	cs := connectTo(t, newHandler(log.New(logs, "", 0), testTools(fixedClock(t, "2026-12-28T12:00:00Z"))))

	tests := []struct {
		name        string
		tool        string
		args        any
		wantError   bool
		wantText    string
		wantTool    string
		wantOutcome callOutcome
	}{
		{"handler error", failToolName, nil, true, textInternalError, failToolName, outcomeInternalError},
		{"handler panic", panicToolName, nil, true, textInternalError, panicToolName, outcomeInternalError},
		{"handler error result", errorResultToolName, nil, true, textInternalError, errorResultToolName, outcomeInternalError},
		{"call after panic works", toolCheckConnection, nil, false, "", toolCheckConnection, outcomeOK},
		{"extra argument", toolCheckConnection, map[string]string{marker + "_NAME": marker + "_VALUE"}, true, argsNoneText, toolCheckConnection, outcomeBadArguments},
		{"wrong-typed arguments", toolCheckConnection, []string{marker}, true, argsNoneText, toolCheckConnection, outcomeBadArguments},
		{"unknown tool", marker + "_TOOL", nil, true, textUnknownTool, unknownName, outcomeUnknownTool},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs.Reset()
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tt.tool, Arguments: tt.args})
			if err != nil {
				t.Fatalf("call returned a protocol error, want a tool result: %v", err)
			}
			if res.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", res.IsError, tt.wantError)
			}
			text := resultText(t, res)
			if tt.wantText != "" && text != tt.wantText {
				t.Errorf("text = %q, want %q", text, tt.wantText)
			}
			if strings.Contains(text, marker) {
				t.Errorf("response carries the marker: %q", text)
			}

			out := strings.TrimSuffix(logs.String(), "\n")
			if strings.Contains(out, marker) {
				t.Errorf("log carries the marker: %q", out)
			}
			if strings.Count(out, "\n") != 0 {
				t.Fatalf("got more than one log line: %q", out)
			}
			m := logLine.FindStringSubmatch(out)
			if m == nil {
				t.Fatalf("log line does not match %q: %q", logPattern, out)
			}
			if m[1] != tt.wantTool || callOutcome(m[2]) != tt.wantOutcome {
				t.Errorf("log tool=%q outcome=%q, want tool=%q outcome=%q", m[1], m[2], tt.wantTool, tt.wantOutcome)
			}
		})
	}
}

func TestListingToolsWritesNoLogLine(t *testing.T) {
	logs := &lockedBuffer{}
	cs := connectTo(t, newHandler(log.New(logs, "", 0), testTools(time.Now)))
	if _, err := cs.ListTools(context.Background(), nil); err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if out := logs.String(); out != "" {
		t.Errorf("listing tools wrote %q, want nothing", out)
	}
}

func TestMiddlewareRecoversPanicOutsideToolCalls(t *testing.T) {
	c := newCalls(log.New(&lockedBuffer{}, "", 0), nil)
	handler := c.middleware(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		panic(marker)
	})
	res, err := handler(context.Background(), "ping", nil)
	if res != nil {
		t.Errorf("result = %v, want nil", res)
	}
	if err == nil || err.Error() != textInternalError {
		t.Errorf("error = %v, want %q", err, textInternalError)
	}
}

func TestNoArgumentsAcceptsOnlyAbsentOrEmpty(t *testing.T) {
	tests := []struct {
		name string
		raw  json.RawMessage
		want bool
	}{
		{"absent", nil, true},
		{"null", json.RawMessage("null"), true},
		{"empty object", json.RawMessage("{}"), true},
		{"one argument", json.RawMessage(`{"a":1}`), false},
		{"array", json.RawMessage("[]"), false},
		{"string", json.RawMessage(`"x"`), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := noArguments(tt.raw); got != tt.want {
				t.Errorf("noArguments(%s) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}
