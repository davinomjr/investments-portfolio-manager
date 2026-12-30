package httpapi

import (
	"log"
	"sync"
	"time"
)

// loginLog writes one info line per login result, and sums refused attempts into
// one line a window per counter type, so a flood of refusals cannot flood the log.
type loginLog struct {
	logger *log.Logger
	window time.Duration
	// after is swapped in tests so a window can be ended on demand.
	after func(d time.Duration, f func())

	mu      sync.Mutex
	refused [2]int  // indexed by known: 0 unknown, 1 known
	pending [2]bool // a window is open for this type
}

func newLoginLog(logger *log.Logger, window time.Duration) *loginLog {
	return &loginLog{
		logger: logger,
		window: window,
		after:  func(d time.Duration, f func()) { time.AfterFunc(d, f) },
	}
}

// loginKind names the counter type. A bool cannot carry a device id, so the log
// never sees one.
func loginKind(known bool) string {
	if known {
		return "known"
	}
	return "unknown"
}

func loginIndex(known bool) int {
	if known {
		return 1
	}
	return 0
}

// wrongAttempt logs a wrong password; count is that counter's count after the attempt.
func (l *loginLog) wrongAttempt(known bool, count int) {
	l.logger.Printf("login wrong password: counter=%s count=%d", loginKind(known), count)
}

// success logs a successful login; count is that counter's count including this attempt, before it is cleared.
func (l *loginLog) success(known bool, count int) {
	l.logger.Printf("login succeeded: counter=%s count=%d", loginKind(known), count)
}

// refusal adds n refused attempts of a type. The first one opens the window; its end
// writes the sum, even if no more refusals come.
func (l *loginLog) refusal(known bool, n int) {
	if n <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	i := loginIndex(known)
	l.refused[i] += n
	if l.pending[i] {
		return
	}
	l.pending[i] = true
	l.after(l.window, func() { l.flush(known) })
}

// flush writes the sum for a type and resets it under the same lock, so a refusal
// after the line starts a new window.
func (l *loginLog) flush(known bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := loginIndex(known)
	l.logger.Printf("login refused: counter=%s count=%d in the last %s", loginKind(known), l.refused[i], l.window)
	l.refused[i] = 0
	l.pending[i] = false
}
