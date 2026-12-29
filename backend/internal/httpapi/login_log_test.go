package httpapi

import (
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/logging"
)

// loginLineSink receives each logged line without its newline.
type loginLineSink struct{ lines chan string }

func (s *loginLineSink) Write(p []byte) (int, error) {
	s.lines <- strings.TrimSuffix(string(p), "\n")
	return len(p), nil
}

// loginTimerSpy holds window ends instead of starting timers, so the test decides when a window ends.
type loginTimerSpy struct {
	mu        sync.Mutex
	fns       []func()
	durations []time.Duration
}

func (s *loginTimerSpy) after(d time.Duration, f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fns = append(s.fns, f)
	s.durations = append(s.durations, d)
}

func (s *loginTimerSpy) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.fns)
}

// requested returns the duration of each timer started so far.
func (s *loginTimerSpy) requested() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Duration(nil), s.durations...)
}

// fire ends every open window, in the order they opened.
func (s *loginTimerSpy) fire() {
	s.mu.Lock()
	fns := s.fns
	s.fns = nil
	s.mu.Unlock()
	for _, f := range fns {
		f()
	}
}

func newLoginTestLog(window time.Duration) (*loginLog, *loginLineSink, *loginTimerSpy) {
	sink := &loginLineSink{lines: make(chan string, 4096)}
	spy := &loginTimerSpy{}
	l := newLoginLog(log.New(sink, "", 0), window)
	l.after = spy.after
	return l, sink, spy
}

// loginNextLine waits for the next line with a deadline generous enough for a slow CI machine.
func loginNextLine(t *testing.T, sink *loginLineSink) string {
	t.Helper()
	select {
	case line := <-sink.lines:
		return line
	case <-time.After(5 * time.Second):
		t.Fatal("no log line within 5s")
		return ""
	}
}

func loginDrained(sink *loginLineSink) []string {
	var out []string
	for {
		select {
		case line := <-sink.lines:
			out = append(out, line)
		default:
			return out
		}
	}
}

func TestLoginLinesMatchFullPattern(t *testing.T) {
	cases := []struct {
		name    string
		write   func(l *loginLog, spy *loginTimerSpy)
		pattern string
	}{
		{
			name:    "wrong unknown",
			write:   func(l *loginLog, _ *loginTimerSpy) { l.wrongAttempt(false, 1) },
			pattern: `^login wrong password: counter=unknown count=1$`,
		},
		{
			name:    "wrong known",
			write:   func(l *loginLog, _ *loginTimerSpy) { l.wrongAttempt(true, 12) },
			pattern: `^login wrong password: counter=known count=12$`,
		},
		{
			name:    "success unknown",
			write:   func(l *loginLog, _ *loginTimerSpy) { l.success(false, 1) },
			pattern: `^login succeeded: counter=unknown count=1$`,
		},
		{
			name:    "success known",
			write:   func(l *loginLog, _ *loginTimerSpy) { l.success(true, 7) },
			pattern: `^login succeeded: counter=known count=7$`,
		},
		{
			name: "refused known",
			write: func(l *loginLog, spy *loginTimerSpy) {
				l.refusal(true, 2)
				spy.fire()
			},
			pattern: `^login refused: counter=known count=2 in the last \S+$`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l, sink, spy := newLoginTestLog(time.Minute)
			tc.write(l, spy)
			line := loginNextLine(t, sink)
			if ok, _ := regexp.MatchString(tc.pattern, line); !ok {
				t.Errorf("line %q does not match %s", line, tc.pattern)
			}
			if extra := loginDrained(sink); len(extra) != 0 {
				t.Errorf("extra lines: %q", extra)
			}
		})
	}
}

func TestLoginParallelRefusalsSumIntoOneLine(t *testing.T) {
	l, sink, spy := newLoginTestLog(time.Hour)
	var wg sync.WaitGroup
	for range 1000 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.refusal(true, 1)
		}()
	}
	wg.Wait()
	if n := spy.count(); n != 1 {
		t.Fatalf("want 1 open window, got %d", n)
	}
	spy.fire()
	want := "login refused: counter=known count=1000 in the last 1h0m0s"
	if got := loginNextLine(t, sink); got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if extra := loginDrained(sink); len(extra) != 0 {
		t.Errorf("extra lines: %q", extra)
	}
}

func TestLoginRefusalsSumPerType(t *testing.T) {
	l, sink, spy := newLoginTestLog(time.Minute)
	l.refusal(true, 2)
	l.refusal(false, 3)
	l.refusal(true, 1)
	l.refusal(false, 1)
	if n := spy.count(); n != 2 {
		t.Fatalf("want 2 open windows, got %d", n)
	}
	for _, d := range spy.requested() {
		if d != time.Minute {
			t.Errorf("window timer got %s want 1m0s", d)
		}
	}
	spy.fire()
	got := map[string]bool{}
	for range 2 {
		got[loginNextLine(t, sink)] = true
	}
	for _, want := range []string{
		"login refused: counter=known count=3 in the last 1m0s",
		"login refused: counter=unknown count=4 in the last 1m0s",
	} {
		if !got[want] {
			t.Errorf("missing %q, got %v", want, got)
		}
	}
}

func TestLoginNoRefusalsNoLine(t *testing.T) {
	l, sink, spy := newLoginTestLog(time.Minute)
	l.refusal(true, 0)
	l.refusal(false, -1)
	if n := spy.count(); n != 0 {
		t.Errorf("want no window, got %d", n)
	}
	spy.fire()
	if extra := loginDrained(sink); len(extra) != 0 {
		t.Errorf("want no lines, got %q", extra)
	}
}

func TestLoginWindowWritesSumWithoutFurtherCall(t *testing.T) {
	l, sink, _ := newLoginTestLog(time.Minute)
	// A stand-in for the window's timer: it fires after 1ms but waits for release,
	// so all three refusals share one window.
	release := make(chan struct{})
	l.after = func(_ time.Duration, f func()) {
		time.AfterFunc(time.Millisecond, func() {
			<-release
			f()
		})
	}
	l.refusal(false, 1)
	l.refusal(false, 1)
	l.refusal(false, 1)
	close(release)
	if got, want := loginNextLine(t, sink), "login refused: counter=unknown count=3 in the last 1m0s"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	l.refusal(false, 1)
	if got, want := loginNextLine(t, sink), "login refused: counter=unknown count=1 in the last 1m0s"; got != want {
		t.Errorf("new window: got %q want %q", got, want)
	}
}

func TestLoginEveryLineRatesAsInfo(t *testing.T) {
	l, sink, spy := newLoginTestLog(time.Minute)
	l.wrongAttempt(false, 1)
	l.wrongAttempt(true, 6)
	l.success(true, 6)
	l.success(false, 0)
	l.refusal(true, 1)
	l.refusal(false, 1)
	spy.fire()
	lines := loginDrained(sink)
	if len(lines) != 6 {
		t.Fatalf("want 6 lines, got %q", lines)
	}
	for _, line := range lines {
		if got := logging.Level(line); got != "info" {
			t.Errorf("Level(%q)=%q want info", line, got)
		}
	}
}

// Uses the timer newLoginLog starts, not a stand-in. One refusal makes the sum
// deterministic, so the only thing that can end the window is its timer.
func TestLoginRealTimerEndsWindow(t *testing.T) {
	sink := &loginLineSink{lines: make(chan string, 16)}
	l := newLoginLog(log.New(sink, "", 0), 20*time.Millisecond)
	l.refusal(false, 1)
	if got, want := loginNextLine(t, sink), "login refused: counter=unknown count=1 in the last 20ms"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// Refusals keep arriving while windows end. Every refusal must appear in exactly
// one line, so a refusal that lands between a line and its reset would be lost.
func TestLoginRefusalsSurviveConcurrentFlush(t *testing.T) {
	const senders, perSender = 8, 400
	l, sink, spy := newLoginTestLog(time.Minute)

	var wg sync.WaitGroup
	for s := range senders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range perSender {
				l.refusal((s+i)%2 == 0, 1)
			}
		}()
	}
	done := make(chan struct{})
	var ender sync.WaitGroup
	ender.Add(1)
	go func() {
		defer ender.Done()
		for {
			select {
			case <-done:
				return
			default:
				spy.fire()
			}
		}
	}()
	wg.Wait()
	close(done)
	ender.Wait()
	spy.fire()

	total := 0
	pattern := regexp.MustCompile(`^login refused: counter=(known|unknown) count=(\d+) in the last 1m0s$`)
	for _, line := range loginDrained(sink) {
		m := pattern.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("bad line %q", line)
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			t.Fatal(err)
		}
		total += n
	}
	if want := senders * perSender; total != want {
		t.Errorf("lines add up to %d refusals, want %d", total, want)
	}
}
