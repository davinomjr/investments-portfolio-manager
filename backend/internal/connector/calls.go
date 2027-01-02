package connector

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// callTimeout bounds one tools/call. It is a variable so tests can shorten it.
var callTimeout = 60 * time.Second

// maxRunningCalls is how many tool calls may run at once, across all tools.
const maxRunningCalls = 2

// callOutcome is the closed set of results written to the log.
type callOutcome string

const (
	methodCallTool                   = "tools/call"
	unknownToolName                  = "unknown"
	outcomeOK            callOutcome = "ok"
	outcomeBadArguments  callOutcome = "bad_arguments"
	outcomeUnknownTool   callOutcome = "unknown_tool"
	outcomeInternalError callOutcome = "internal_error"
	outcomeTimeout       callOutcome = "timeout"
	textInternalError                = "the connector failed; try again later"
	textTimeout                      = "the tool ran longer than 60 seconds and was stopped; try again later"
	textUnknownTool                  = "unknown tool; the connector has no tool with that name"
	logFormat                        = "mcp call tool=%s outcome=%s duration_ms=%d result_bytes=%d"
)

// badArgument is a refusal a tool makes itself. Its text is fixed: it never repeats what was sent.
type badArgument string

func (b badArgument) Error() string { return string(b) }

// argsKey carries a call's parsed arguments in its context.
type argsKey struct{}

// argValues returns the parsed arguments of the call, by name.
func argValues(ctx context.Context) map[string]any {
	values, _ := ctx.Value(argsKey{}).(map[string]any)
	return values
}

// calls wraps every method the server receives. Every error from a tool call
// that reaches it is replaced with fixed text. Errors the SDK raises before it
// (bad params, unknown methods, mismatched headers) are not covered here.
type calls struct {
	logger *log.Logger
	decls  map[string][]argument // tool name to its declared arguments
	places chan struct{}         // one slot per running tool call
}

func newCalls(logger *log.Logger, tools []tool) *calls {
	c := &calls{logger: logger, decls: make(map[string][]argument, len(tools)), places: make(chan struct{}, maxRunningCalls)}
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
	values, msg := parseArgs(params.Name, decl, params.Arguments)
	if msg != "" {
		outcome = outcomeBadArguments
		return failure(msg), nil
	}

	ctx, cancel := context.WithTimeout(context.WithValue(ctx, argsKey{}, values), callTimeout)
	defer cancel()
	select {
	case c.places <- struct{}{}:
	case <-ctx.Done():
		outcome, res = stopped(ctx)
		return res, nil
	}
	// A place can free up just as the deadline passes; a call whose time is up must not start.
	if ctx.Err() != nil {
		<-c.places
		outcome, res = stopped(ctx)
		return res, nil
	}
	type answer struct {
		res mcp.Result
		err error
	}
	// The tool runs in its own goroutine so one that ignores its context cannot hold
	// the request. Its panics are recovered there, because call's recover cannot see them.
	// The place is given back here, so a tool that ignores its context keeps it until it returns.
	done := make(chan answer, 1)
	go func() {
		defer func() { <-c.places }()
		var a answer
		defer func() {
			if recover() != nil {
				a = answer{err: errors.New(textInternalError)}
			}
			done <- a
		}()
		a.res, a.err = next(ctx, method, req)
	}()
	select {
	case a := <-done:
		res, err = a.res, a.err
	case <-ctx.Done():
		outcome, res = stopped(ctx)
		return res, nil
	}
	var bad badArgument
	if errors.As(err, &bad) {
		outcome = outcomeBadArguments
		return failure(string(bad)), nil
	}
	out, ok := res.(*mcp.CallToolResult)
	if err != nil || !ok || out.IsError {
		outcome = outcomeInternalError
		return failure(textInternalError), nil
	}
	outcome = outcomeOK
	return res, nil
}

// stopped is the answer for a call whose context ended before its tool returned.
func stopped(ctx context.Context) (callOutcome, mcp.Result) {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return outcomeTimeout, failure(textTimeout)
	}
	return outcomeInternalError, failure(textInternalError)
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
