package httpapi

import (
	"sync"
	"time"
)

const (
	loginFreeAttempts = 5
	loginMaxLevel     = 11
)

// loginWaits is the wait started by an attempt that leaves the count at the index.
var loginWaits = [loginMaxLevel + 1]time.Duration{
	6:  30 * time.Second,
	7:  60 * time.Second,
	8:  120 * time.Second,
	9:  240 * time.Second,
	10: 480 * time.Second,
	11: 900 * time.Second,
}

// loginCounter is the count as of its last counted attempt. It is lowered when read,
// so no timer is needed.
type loginCounter struct {
	level int
	last  time.Time
	until time.Time
}

// current returns the count at now. Each full hour since last lowers it by one;
// a clock that moved back counts as no time passed.
func (c loginCounter) current(now time.Time) int {
	hours := int(max(now.Sub(c.last), 0) / time.Hour)
	return max(c.level-hours, 0)
}

// loginLimit limits wrong passwords. Unknown devices share one counter, and each
// known device has its own, so no device can delay another.
type loginLimit struct {
	mu      sync.Mutex
	now     func() time.Time
	unknown loginCounter
	known   map[string]loginCounter
}

// newLoginLimit returns a limit that reads the time from now.
func newLoginLimit(now func() time.Time) *loginLimit {
	return &loginLimit{now: now, known: map[string]loginCounter{}}
}

// start counts an attempt by device; "" is an unknown device. A refused attempt
// counts nothing and returns the time left. Check and count happen under one lock,
// so concurrent attempts cannot all pass the same wait.
func (l *loginLimit) start(device string) (level int, left time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	c := l.counter(device)
	if wait := c.until.Sub(now); wait > 0 {
		return c.current(now), wait, false
	}
	l.sweep(now)
	level = min(c.current(now)+1, loginMaxLevel)
	next := loginCounter{level: level, last: now}
	if level > loginFreeAttempts {
		next.until = now.Add(loginWaits[level])
	}
	l.store(device, next)
	return level, 0, true
}

// succeed clears the count of device. A known device leaves the map.
func (l *loginLimit) succeed(device string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if device == "" {
		l.unknown = loginCounter{}
		return
	}
	delete(l.known, device)
}

// level returns the count of device now, without counting an attempt.
func (l *loginLimit) level(device string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.counter(device).current(l.now())
}

func (l *loginLimit) counter(device string) loginCounter {
	if device == "" {
		return l.unknown
	}
	return l.known[device]
}

func (l *loginLimit) store(device string, c loginCounter) {
	if device == "" {
		l.unknown = c
		return
	}
	l.known[device] = c
}

// sweep drops known counters that have decayed to zero, so the map only holds recent devices.
// It assumes the clock does not run back, which time.Now's monotonic reading ensures.
func (l *loginLimit) sweep(now time.Time) {
	for device, c := range l.known {
		if c.current(now) == 0 {
			delete(l.known, device)
		}
	}
}
