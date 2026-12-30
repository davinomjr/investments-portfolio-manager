package connector

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// callOutcome is the closed set of results written to the log.
type callOutcome string

const (
	methodCallTool                   = "tools/call"
	unknownToolName                  = "unknown"
	outcomeOK            callOutcome = "ok"
	outcomeBadArguments  callOutcome = "bad_arguments"
	outcomeUnknownTool   callOutcome = "unknown_tool"
	outcomeInternalError callOutcome = "internal_error"
	textInternalError                = "the connector failed; try again later"
	textUnknownTool                  = "unknown tool; the connector has no tool with that name"
	logFormat                        = "mcp call tool=%s outcome=%s duration_ms=%d result_bytes=%d"
)

// calls wraps every method the server receives. Every error from a tool call
// that reaches it is replaced with fixed text. Errors the SDK raises before it
// (bad params, unknown methods, mismatched headers) are not covered here.
type calls struct {
	logger *log.Logger
	decls  map[string][]argument // tool name to its declared arguments
}

func newCalls(logger *log.Logger, tools []tool) *calls {
	c := &calls{logger: logger, decls: make(map[string][]argument, len(tools))}
	for _, t := range tools {
		c.decls[t.name] = t.args
	}
	return c
}

func (c *calls) middleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (res mcp.Result, err error) {
		// The SDK runs handlers without recovering, so a panic here would stop the process.
		defer func() {
			if recover() != nil {
				res, err = nil, errors.New(textInternalError)
			}
		}()
		if method != methodCallTool {
			return next(ctx, method, req)
		}
		return c.call(ctx, next, method, req)
	}
}

func (c *calls) call(ctx context.Context, next mcp.MethodHandler, method string, req mcp.Request) (res mcp.Result, err error) {
	start := time.Now()
	name, outcome := unknownToolName, outcomeInternalError
	defer func() {
		if recover() != nil {
			res, err = failure(textInternalError), nil
		}
		c.logCall(name, outcome, start, res)
	}()

	params, _ := req.GetParams().(*mcp.CallToolParamsRaw)
	if params == nil {
		outcome = outcomeUnknownTool
		return failure(textUnknownTool), nil
	}
	decl, known := c.decls[params.Name]
	if !known {
		outcome = outcomeUnknownTool
		return failure(textUnknownTool), nil
	}
	name = params.Name
	if _, msg := parseArgs(params.Name, decl, params.Arguments); msg != "" {
		outcome = outcomeBadArguments
		return failure(msg), nil
	}

	res, err = next(ctx, method, req)
	out, ok := res.(*mcp.CallToolResult)
	if err != nil || !ok || out.IsError {
		outcome = outcomeInternalError
		return failure(textInternalError), nil
	}
	outcome = outcomeOK
	return res, nil
}

func failure(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// logCall writes the one line for a call: tool, outcome, duration and the size of the text sent back.
func (c *calls) logCall(name string, outcome callOutcome, start time.Time, res mcp.Result) {
	size := 0
	if r, ok := res.(*mcp.CallToolResult); ok {
		for _, content := range r.Content {
			if text, ok := content.(*mcp.TextContent); ok {
				size += len(text.Text)
			}
		}
	}
	c.logger.Printf(logFormat, name, outcome, time.Since(start).Milliseconds(), size)
}
