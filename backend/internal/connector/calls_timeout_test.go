package connector

import (
	"context"
	"log"
	"regexp"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPCallTimeoutReturnsFixedText(t *testing.T) {
	const blockTool = "block_tool"
	const wantText = "the tool ran longer than 60 seconds and was stopped; try again later"

	old := callTimeout
	callTimeout = 50 * time.Millisecond
	t.Cleanup(func() { callTimeout = old })

	// The tool ignores its context and waits here until the test ends.
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	tools := append(testTools(time.Now), tool{
		name: blockTool,
		desc: "Blocks until the test ends.",
		handler: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			<-release
			return &mcp.CallToolResult{}, nil
		},
	})

	logs := &lockedBuffer{}
	cs := connectTo(t, newHandler(log.New(logs, "", 0), tools))
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: blockTool})
	if err != nil {
		t.Fatalf("call returned a protocol error, want a tool result: %v", err)
	}
	if !res.IsError {
		t.Error("IsError = false, want true")
	}
	if text := resultText(t, res); text != wantText {
		t.Errorf("text = %q, want %q", text, wantText)
	}

	out := logs.String()
	if n := len(regexp.MustCompile(`\n`).FindAllString(out, -1)); n != 1 {
		t.Fatalf("got %d log lines, want 1: %q", n, out)
	}
	m := logLine.FindStringSubmatch(out[:len(out)-1])
	if m == nil {
		t.Fatalf("log line does not match %q: %q", logPattern, out)
	}
	if m[1] != blockTool || callOutcome(m[2]) != outcomeTimeout {
		t.Errorf("log tool=%q outcome=%q, want tool=%q outcome=timeout", m[1], m[2], blockTool)
	}
}
