package connector

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/models"
)

const (
	gaugeToolName = "gauge_tool"
	holdToolName  = "hold_tool"
	quickToolName = "quick_tool"
	quickText     = "quick"
	placeWait     = 5 * time.Second
)

// gate holds a tool until the test opens it. reset starts a new round.
type gate struct {
	mu     sync.Mutex
	ch     chan struct{}
	opened bool
}

func newGate() *gate { return &gate{ch: make(chan struct{})} }

func (g *gate) wait() {
	g.mu.Lock()
	ch := g.ch
	g.mu.Unlock()
	<-ch
}

func (g *gate) open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.opened {
		g.opened = true
		close(g.ch)
	}
}

func (g *gate) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ch = make(chan struct{})
	g.opened = false
}

// gauge counts the tools running at once. Each one waits until two run together,
// so the peak is reached whenever the places allow it.
type gauge struct {
	mu      sync.Mutex
	running int
	peak    int
	entered int
	full    chan struct{}
	once    sync.Once
}

func newGauge() *gauge { return &gauge{full: make(chan struct{})} }

func (g *gauge) hold() {
	g.mu.Lock()
	g.running++
	g.entered++
	if g.running > g.peak {
		g.peak = g.running
	}
	if g.running == maxRunningCalls {
		g.once.Do(func() { close(g.full) })
	}
	g.mu.Unlock()
	select {
	case <-g.full:
	case <-time.After(placeWait):
	}
	g.mu.Lock()
	g.running--
	g.mu.Unlock()
}

func (g *gauge) counts() (entered, peak int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.entered, g.peak
}

// gateReader sends every read of the data tools through one gauge.
type gateReader struct{ g *gauge }

func (r gateReader) Cashflow(context.Context) (models.Cashflow, error) {
	r.g.hold()
	return models.Cashflow{}, nil
}

func (r gateReader) TransactionList(context.Context, models.TransactionFilter) (models.TransactionList, error) {
	r.g.hold()
	return models.TransactionList{}, nil
}

func (r gateReader) PositionList(context.Context) (models.PositionList, error) {
	r.g.hold()
	return models.PositionList{}, nil
}

func (r gateReader) DepositList(context.Context) (models.DepositList, error) {
	r.g.hold()
	return models.DepositList{}, nil
}

func (r gateReader) HistoryList(context.Context, models.HistoryQuery) (models.HistoryList, error) {
	r.g.hold()
	return models.HistoryList{}, nil
}

func setCallTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := callTimeout
	callTimeout = d
	t.Cleanup(func() { callTimeout = old })
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// answerText returns the text of a single-text result, or "" for any other shape.
func answerText(res *mcp.CallToolResult) string {
	if res == nil || len(res.Content) != 1 {
		return ""
	}
	text, _ := res.Content[0].(*mcp.TextContent)
	if text == nil {
		return ""
	}
	return text.Text
}

func awaitSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(placeWait):
		t.Fatal("a tool did not start")
	}
}

func waitWithin(t *testing.T, wg *sync.WaitGroup) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(placeWait):
		t.Fatal("calls did not finish")
	}
}

// startHolds runs call n times in the background and returns once each has reached its tool.
func startHolds(t *testing.T, entered <-chan struct{}, n int, call func()) *sync.WaitGroup {
	t.Helper()
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			call()
		}()
	}
	for i := 0; i < n; i++ {
		awaitSignal(t, entered)
	}
	return &wg
}

// blockedServer has a tool that holds its place until the gate opens, and a tool that answers at once.
type blockedServer struct {
	cs       *mcp.ClientSession
	gate     *gate
	entered  chan struct{}
	returned sync.WaitGroup
	runs     atomic.Int32
}

func newBlockedServer(t *testing.T, logs *lockedBuffer) *blockedServer {
	t.Helper()
	bs := &blockedServer{gate: newGate(), entered: make(chan struct{}, 8)}
	bs.returned.Add(maxRunningCalls)
	t.Cleanup(bs.gate.open)
	quick := tool{
		name: quickToolName,
		desc: "Answers at once.",
		handler: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			bs.runs.Add(1)
			return textResult(quickText), nil
		},
	}
	hold := tool{
		name: holdToolName,
		desc: "Holds its place until the test releases it.",
		handler: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			defer bs.returned.Done()
			bs.entered <- struct{}{}
			bs.gate.wait()
			return textResult("late"), nil
		},
	}
	bs.cs = connectTo(t, newHandler(log.New(logs, "", 0), []tool{hold, quick}))
	return bs
}

// holdAll starts one holding call per place and returns once all of them are running.
func (bs *blockedServer) holdAll(t *testing.T) *sync.WaitGroup {
	t.Helper()
	return startHolds(t, bs.entered, maxRunningCalls, func() {
		if _, err := bs.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: holdToolName}); err != nil {
			t.Errorf("holding call: %v", err)
		}
	})
}

func (bs *blockedServer) call(t *testing.T, name string) (string, bool) {
	t.Helper()
	res, err := bs.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return answerText(res), res.IsError
}

func TestMCPEightCallsRunTwoAtATime(t *testing.T) {
	g := newGauge()
	tools := []tool{{
		name: gaugeToolName,
		desc: "Holds its place until two calls run together.",
		handler: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			g.hold()
			return textResult(quickText), nil
		},
	}}
	cs := connectTo(t, newHandler(log.New(&lockedBuffer{}, "", 0), tools))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: gaugeToolName})
			if err != nil {
				t.Errorf("call: %v", err)
				return
			}
			if res.IsError || answerText(res) != quickText {
				t.Errorf("answer = %q (error %v), want %q", answerText(res), res.IsError, quickText)
			}
		}()
	}
	wg.Wait()
	if entered, peak := g.counts(); entered != 8 || peak != maxRunningCalls {
		t.Errorf("ran %d calls with a peak of %d at once, want 8 calls and a peak of %d", entered, peak, maxRunningCalls)
	}
}

func TestMCPEightDataCallsThroughNewRunTwoAtATime(t *testing.T) {
	names := []string{
		toolCashFlowOverview, toolSpendingByCategory, toolCommitments, toolTransactions,
		toolPositions, toolLots, toolHistory, toolCashFlowOverview,
	}
	g := newGauge()
	cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(&lockedBuffer{}, "", 0), gateReader{g}))
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name})
			if err != nil {
				t.Errorf("call %s: %v", name, err)
				return
			}
			if res.IsError {
				t.Errorf("call %s answered an error: %q", name, answerText(res))
			}
		}()
	}
	wg.Wait()
	if entered, peak := g.counts(); entered != len(names) || peak != maxRunningCalls {
		t.Errorf("reader ran %d times with a peak of %d at once, want %d and %d", entered, peak, len(names), maxRunningCalls)
	}
}

func TestMCPStuckToolKeepsItsPlace(t *testing.T) {
	setCallTimeout(t, 200*time.Millisecond)
	bs := newBlockedServer(t, &lockedBuffer{})
	if text, isErr := bs.call(t, holdToolName); !isErr || text != textTimeout {
		t.Errorf("stuck call answer = %q (error %v), want the time-limit text", text, isErr)
	}
	if text, _ := bs.call(t, quickToolName); text != quickText {
		t.Errorf("with one place still held, quick answer = %q, want %q", text, quickText)
	}
	if text, _ := bs.call(t, holdToolName); text != textTimeout {
		t.Errorf("second stuck call answer = %q, want the time-limit text", text)
	}
	if text, _ := bs.call(t, quickToolName); text != textTimeout {
		t.Errorf("with both places held, quick answer = %q, want the time-limit text", text)
	}
	if n := bs.runs.Load(); n != 1 {
		t.Errorf("quick tool ran %d times, want 1", n)
	}
	bs.gate.open()
	waitWithin(t, &bs.returned)
	if text, _ := bs.call(t, quickToolName); text != quickText {
		t.Errorf("after the stuck tools returned, quick answer = %q, want %q", text, quickText)
	}
}

func TestMCPCallWaitsForPlaceThenTimesOut(t *testing.T) {
	setCallTimeout(t, 200*time.Millisecond)
	bs := newBlockedServer(t, &lockedBuffer{})
	holders := bs.holdAll(t)

	start := time.Now()
	text, isErr := bs.call(t, quickToolName)
	waited := time.Since(start)
	if !isErr || text != textTimeout {
		t.Errorf("answer = %q (error %v), want the time-limit text", text, isErr)
	}
	if waited < 200*time.Millisecond || waited > placeWait {
		t.Errorf("waited %v, want at least the 200ms limit counted from the call", waited)
	}
	if n := bs.runs.Load(); n != 0 {
		t.Errorf("quick tool ran %d times with both places taken, want 0", n)
	}

	bs.gate.open()
	waitWithin(t, &bs.returned)
	waitWithin(t, holders)
	if text, _ := bs.call(t, quickToolName); text != quickText {
		t.Errorf("after a place was free, quick answer = %q, want %q", text, quickText)
	}
}

func TestMCPTimedOutCallWritesOneLine(t *testing.T) {
	setCallTimeout(t, 200*time.Millisecond)
	logs := &lockedBuffer{}
	bs := newBlockedServer(t, logs)
	holders := bs.holdAll(t)
	if text, isErr := bs.call(t, quickToolName); !isErr || text != textTimeout {
		t.Errorf("answer = %q (error %v), want the time-limit text", text, isErr)
	}
	bs.gate.open()
	waitWithin(t, &bs.returned)
	waitWithin(t, holders)

	lines := strings.Split(strings.TrimSuffix(logs.String(), "\n"), "\n")
	if len(lines) != maxRunningCalls+1 {
		t.Fatalf("got %d log lines, want %d: %q", len(lines), maxRunningCalls+1, logs.String())
	}
	quick := 0
	for _, line := range lines {
		m := logLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("log line does not match %q: %q", logPattern, line)
		}
		if m[1] != quickToolName {
			continue
		}
		quick++
		if callOutcome(m[2]) != outcomeTimeout {
			t.Errorf("outcome = %q, want %q", m[2], outcomeTimeout)
		}
	}
	if quick != 1 {
		t.Errorf("got %d log lines for the waiting call, want 1", quick)
	}
}

func TestMCPRefusedCallsAnswerWhileBothPlacesAreTaken(t *testing.T) {
	setCallTimeout(t, time.Second)
	bs := newBlockedServer(t, &lockedBuffer{})
	holders := bs.holdAll(t)
	tests := []struct {
		name   string
		params *mcp.CallToolParams
		want   string
	}{
		{"unknown tool", &mcp.CallToolParams{Name: "no_such_tool"}, textUnknownTool},
		{"extra argument", &mcp.CallToolParams{Name: quickToolName, Arguments: map[string]any{"mkrsecret": 1}}, "takes no arguments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			res, err := bs.cs.CallTool(context.Background(), tt.params)
			if err != nil {
				t.Fatalf("call: %v", err)
			}
			if elapsed := time.Since(start); elapsed >= time.Second {
				t.Errorf("answered after %v, want at once", elapsed)
			}
			if !res.IsError || !strings.Contains(answerText(res), tt.want) {
				t.Errorf("answer = %q (error %v), want it to contain %q", answerText(res), res.IsError, tt.want)
			}
		})
	}
	bs.gate.open()
	waitWithin(t, &bs.returned)
	waitWithin(t, holders)
}

// placeRig runs calls through the middleware without HTTP, so a test controls the caller's context.
type placeRig struct {
	h       mcp.MethodHandler
	entered chan struct{}
	gate    *gate
}

func newPlaceRig(t *testing.T) *placeRig {
	t.Helper()
	rig := &placeRig{entered: make(chan struct{}, 8), gate: newGate()}
	stubs := map[string]func(context.Context) (mcp.Result, error){
		quickToolName: func(context.Context) (mcp.Result, error) {
			return textResult(quickText), nil
		},
		holdToolName: func(context.Context) (mcp.Result, error) {
			rig.entered <- struct{}{}
			rig.gate.wait()
			return textResult("late"), nil
		},
		failToolName: func(context.Context) (mcp.Result, error) {
			return nil, errors.New(marker + " failed")
		},
		panicToolName: func(context.Context) (mcp.Result, error) {
			panic(marker)
		},
	}
	tools := make([]tool, 0, len(stubs))
	for name := range stubs {
		tools = append(tools, tool{name: name})
	}
	c := newCalls(log.New(&lockedBuffer{}, "", 0), tools)
	rig.h = c.middleware(func(ctx context.Context, _ string, req mcp.Request) (mcp.Result, error) {
		return stubs[req.GetParams().(*mcp.CallToolParamsRaw).Name](ctx)
	})
	return rig
}

func (rig *placeRig) call(ctx context.Context, name string) (*mcp.CallToolResult, error) {
	res, err := rig.h(ctx, methodCallTool, &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: name}})
	out, _ := res.(*mcp.CallToolResult)
	return out, err
}

func (rig *placeRig) holdAll(t *testing.T) *sync.WaitGroup {
	t.Helper()
	return startHolds(t, rig.entered, maxRunningCalls, func() {
		_, _ = rig.call(context.Background(), holdToolName)
	})
}

func TestMCPPlaceComesBackAfterEachOutcome(t *testing.T) {
	setCallTimeout(t, 200*time.Millisecond)
	bg := context.Background()
	tests := []struct {
		name  string
		round func(t *testing.T, rig *placeRig)
	}{
		{"answer", func(t *testing.T, rig *placeRig) {
			res, err := rig.call(bg, quickToolName)
			if err != nil || res.IsError || answerText(res) != quickText {
				t.Errorf("answer = %q (error %v), want %q", answerText(res), err, quickText)
			}
		}},
		{"error", func(t *testing.T, rig *placeRig) {
			res, err := rig.call(bg, failToolName)
			if err != nil || !res.IsError || answerText(res) != textInternalError {
				t.Errorf("answer = %q (error %v), want %q", answerText(res), err, textInternalError)
			}
		}},
		{"panic", func(t *testing.T, rig *placeRig) {
			res, err := rig.call(bg, panicToolName)
			if err != nil || !res.IsError || answerText(res) != textInternalError {
				t.Errorf("answer = %q (error %v), want %q", answerText(res), err, textInternalError)
			}
		}},
		{"caller left while waiting", func(t *testing.T, rig *placeRig) {
			rig.gate.reset()
			holders := rig.holdAll(t)
			gone, cancel := context.WithCancel(bg)
			cancel()
			res, err := rig.call(gone, quickToolName)
			if err != nil || !res.IsError || answerText(res) != textInternalError {
				t.Errorf("answer = %q (error %v), want %q", answerText(res), err, textInternalError)
			}
			rig.gate.open()
			waitWithin(t, holders)
		}},
		{"caller left while running", func(t *testing.T, rig *placeRig) {
			rig.gate.reset()
			gone, cancel := context.WithCancel(bg)
			left := make(chan struct{})
			go func() {
				defer close(left)
				_, _ = rig.call(gone, holdToolName)
			}()
			awaitSignal(t, rig.entered)
			cancel()
			awaitSignal(t, left)
			rig.gate.open()
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newPlaceRig(t)
			for round := 1; round <= maxRunningCalls+2; round++ {
				tt.round(t, rig)
				res, err := rig.call(bg, quickToolName)
				if err != nil || res.IsError || answerText(res) != quickText {
					t.Fatalf("round %d: the next call answered %q (error %v), want %q: a place was not given back", round, answerText(res), err, quickText)
				}
			}
		})
	}
}
