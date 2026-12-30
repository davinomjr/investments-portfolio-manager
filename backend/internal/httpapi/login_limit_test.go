package httpapi

import (
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type loginClockAt struct{ t time.Time }

func (c *loginClockAt) now() time.Time { return c.t }

// loginLevel returns the count of device at the limit's clock, without counting an attempt.
func loginLevel(l *loginLimit, device string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.counter(device).current(l.now())
}

var loginStart = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

// loginWantWait is the wait after the n-th accepted attempt in a row.
func loginWantWait(n int) time.Duration {
	switch {
	case n < 6:
		return 0
	case n == 6:
		return 30 * time.Second
	case n == 7:
		return 60 * time.Second
	case n == 8:
		return 120 * time.Second
	case n == 9:
		return 240 * time.Second
	case n == 10:
		return 480 * time.Second
	default:
		return 900 * time.Second
	}
}

// loginReach makes count accepted attempts, waiting out each wait, and leaves the
// clock at the time of the last one.
func loginReach(t *testing.T, l *loginLimit, clock *loginClockAt, device string, count int) {
	t.Helper()
	for n := 1; n <= count; n++ {
		if _, _, ok := l.start(device); !ok {
			t.Fatalf("attempt %d on %q refused", n, device)
		}
		if n < count {
			clock.t = clock.t.Add(loginWantWait(n))
		}
	}
}

func TestLoginWaitSchedule(t *testing.T) {
	clock := &loginClockAt{t: loginStart}
	l := newLoginLimit(clock.now)
	for n := 1; n <= 12; n++ {
		level, _, ok := l.start("")
		wantLevel := min(n, 11)
		if !ok || level != wantLevel {
			t.Fatalf("attempt %d: level %d accepted %v, want level %d accepted", n, level, ok, wantLevel)
		}
		wait := loginWantWait(n)
		if wait == 0 {
			continue
		}
		if _, left, ok := l.start(""); ok || left != wait {
			t.Fatalf("attempt %d: probe accepted %v with %v left, want refused with %v", n, ok, left, wait)
		}
		clock.t = clock.t.Add(wait - time.Nanosecond)
		if _, left, ok := l.start(""); ok || left != time.Nanosecond {
			t.Fatalf("attempt %d: one nanosecond before the end: accepted %v with %v left, want refused with 1ns", n, ok, left)
		}
		clock.t = clock.t.Add(time.Nanosecond)
	}
}

func TestLoginRefusalChangesNothing(t *testing.T) {
	clock := &loginClockAt{t: loginStart}
	l := newLoginLimit(clock.now)
	loginReach(t, l, clock, "", 6)
	start := clock.t
	const step = 290 * time.Millisecond
	for i := 1; i <= 100; i++ {
		clock.t = start.Add(time.Duration(i) * step)
		level, left, ok := l.start("")
		want := 30*time.Second - time.Duration(i)*step
		if ok || left != want || level != 6 {
			t.Fatalf("probe %d: level %d left %v accepted %v, want level 6 left %v refused", i, level, left, ok, want)
		}
	}
	clock.t = start.Add(30*time.Second - time.Nanosecond)
	if _, left, ok := l.start(""); ok || left != time.Nanosecond {
		t.Fatalf("before the end: accepted %v with %v left, want refused with 1ns", ok, left)
	}
	clock.t = start.Add(30 * time.Second)
	if level, _, ok := l.start(""); !ok || level != 7 {
		t.Fatalf("at the end: level %d accepted %v, want level 7 accepted", level, ok)
	}
}

func TestLoginDecayOneLevelPerHour(t *testing.T) {
	tests := []struct {
		name   string
		device string
	}{
		{"unknown", ""},
		{"known", "device-a"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clock := &loginClockAt{t: loginStart}
			l := newLoginLimit(clock.now)
			loginReach(t, l, clock, tc.device, 11)
			last := clock.t
			for k := 1; k <= 11; k++ {
				clock.t = last.Add(time.Duration(k)*time.Hour - time.Nanosecond)
				if got := loginLevel(l, tc.device); got != 12-k {
					t.Fatalf("%d hours less 1ns: level %d, want %d", k, got, 12-k)
				}
				clock.t = last.Add(time.Duration(k) * time.Hour)
				if got := loginLevel(l, tc.device); got != 11-k {
					t.Fatalf("%d hours: level %d, want %d", k, got, 11-k)
				}
			}
		})
	}
}

func TestLoginClockMovedBackKeepsCount(t *testing.T) {
	clock := &loginClockAt{t: loginStart}
	l := newLoginLimit(clock.now)
	loginReach(t, l, clock, "", 3)
	clock.t = loginStart.Add(-2 * time.Hour)
	if got := loginLevel(l, ""); got != 3 {
		t.Fatalf("level %d after the clock moved back two hours, want 3", got)
	}
}

func TestLoginConcurrentStartsAdmitSix(t *testing.T) {
	for _, device := range []string{"", "device-a"} {
		t.Run(fmt.Sprintf("device %q", device), func(t *testing.T) {
			clock := &loginClockAt{t: loginStart}
			l := newLoginLimit(clock.now)
			var accepted atomic.Int64
			var wg sync.WaitGroup
			for range 100 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, _, ok := l.start(device); ok {
						accepted.Add(1)
					}
				}()
			}
			wg.Wait()
			if got := accepted.Load(); got != 6 {
				t.Fatalf("accepted %d starts, want 6", got)
			}
			if got := loginLevel(l, device); got != 6 {
				t.Fatalf("level %d after the burst, want 6", got)
			}
			l.succeed(device)
			if got := loginLevel(l, device); got != 0 {
				t.Fatalf("level %d after success, want 0", got)
			}
			if _, _, ok := l.start(device); !ok {
				t.Fatal("start refused after success, want accepted")
			}
		})
	}
}

func TestLoginSuccessResetsOnlyItsOwnCounter(t *testing.T) {
	clock := &loginClockAt{t: loginStart}
	l := newLoginLimit(clock.now)
	loginReach(t, l, clock, "", 3)
	loginReach(t, l, clock, "device-a", 4)
	loginReach(t, l, clock, "device-b", 2)
	l.succeed("device-a")
	want := map[string]int{"": 3, "device-a": 0, "device-b": 2}
	for device, w := range want {
		if got := loginLevel(l, device); got != w {
			t.Fatalf("level(%q) = %d after success on device-a, want %d", device, got, w)
		}
	}
	if n := len(l.known); n != 1 {
		t.Fatalf("known map has %d entries after success, want 1", n)
	}
	l.succeed("")
	if got := loginLevel(l, ""); got != 0 {
		t.Fatalf("unknown level %d after its success, want 0", got)
	}
	if got := loginLevel(l, "device-b"); got != 2 {
		t.Fatalf("device-b level %d after unknown success, want 2", got)
	}
}

func TestLoginKeysAreIndependent(t *testing.T) {
	clock := &loginClockAt{t: loginStart}
	l := newLoginLimit(clock.now)
	loginReach(t, l, clock, "device-a", 6)
	for _, device := range []string{"", "device-b"} {
		if level, _, ok := l.start(device); !ok || level != 1 {
			t.Fatalf("start(%q) during device-a's wait: level %d accepted %v, want level 1 accepted", device, level, ok)
		}
	}
	if _, left, ok := l.start("device-a"); ok || left != 30*time.Second {
		t.Fatalf("device-a during its own wait: accepted %v left %v, want refused with 30s", ok, left)
	}
	loginReach(t, l, clock, "", 5)
	if _, left, ok := l.start(""); ok || left != 30*time.Second {
		t.Fatalf("unknown during its own wait: accepted %v left %v, want refused with 30s", ok, left)
	}
	if _, _, ok := l.start("device-b"); !ok {
		t.Fatal("device-b refused during the unknown wait, want accepted")
	}
}

func TestLoginMapIsBounded(t *testing.T) {
	const devices = 1000
	t.Run("decay", func(t *testing.T) {
		clock := &loginClockAt{t: loginStart}
		l := newLoginLimit(clock.now)
		for i := range devices {
			if _, _, ok := l.start(fmt.Sprintf("device-%d", i)); !ok {
				t.Fatalf("device %d refused", i)
			}
		}
		if n := len(l.known); n != devices {
			t.Fatalf("known map has %d entries, want %d", n, devices)
		}
		clock.t = clock.t.Add(11 * time.Hour)
		if _, _, ok := l.start(""); !ok {
			t.Fatal("unknown attempt refused")
		}
		if n := len(l.known); n != 0 {
			t.Fatalf("known map has %d entries after 11 hours, want 0", n)
		}
	})
	t.Run("success", func(t *testing.T) {
		clock := &loginClockAt{t: loginStart}
		l := newLoginLimit(clock.now)
		for i := range devices {
			device := fmt.Sprintf("device-%d", i)
			if _, _, ok := l.start(device); !ok {
				t.Fatalf("device %d refused", i)
			}
			l.succeed(device)
			if n := len(l.known); n != 0 {
				t.Fatalf("known map has %d entries after device %d succeeded, want 0", n, i)
			}
		}
	})
}

// loginRef is the reference model. It keeps every event per key and replays them,
// and shares no code with loginLimit.
type loginRef struct {
	events map[string][]loginRefEvent
}

type loginRefEvent struct {
	at    time.Time
	reset bool
}

func refHours(from, to time.Time) int {
	if to.Before(from) {
		return 0
	}
	return int(to.Sub(from) / time.Hour)
}

// refWait doubles from 30s at level 6 and stops at 900s.
func refWait(level int) time.Duration {
	return min(30*time.Second<<(level-6), 900*time.Second)
}

// folded replays the events of key: the level after the last one, its time, and whether it was a counted attempt.
func (m *loginRef) folded(key string) (level int, at time.Time, counted bool) {
	for _, e := range m.events[key] {
		if e.reset {
			level, counted = 0, false
		} else {
			level = min(max(level-refHours(at, e.at), 0)+1, 11)
			counted = true
		}
		at = e.at
	}
	return level, at, counted
}

func (m *loginRef) level(key string, now time.Time) int {
	lvl, at, _ := m.folded(key)
	return max(lvl-refHours(at, now), 0)
}

func (m *loginRef) start(key string, now time.Time) (ok bool, left time.Duration, level int) {
	lvl, at, counted := m.folded(key)
	if counted && lvl >= 6 {
		end := at.Add(refWait(lvl))
		if now.Before(end) {
			return false, end.Sub(now), m.level(key, now)
		}
	}
	m.events[key] = append(m.events[key], loginRefEvent{at: now})
	return true, 0, m.level(key, now)
}

func (m *loginRef) succeed(key string, now time.Time) {
	m.events[key] = append(m.events[key], loginRefEvent{at: now, reset: true})
}

// loginRandomStep only moves forward: eviction assumes a clock that does not run back.
func loginRandomStep(rng *rand.Rand) time.Duration {
	switch rng.IntN(3) {
	case 0:
		return time.Duration(rng.Int64N(int64(2 * time.Minute)))
	case 1:
		return time.Duration(rng.Int64N(int64(3 * time.Hour)))
	default:
		return time.Duration(rng.Int64N(int64(30 * time.Minute)))
	}
}

// loginRun applies seeded random starts, successes and clock steps to the limit and to
// the reference, and fails at the first difference. The seed is in every message.
func loginRun(t *testing.T, seed uint64, steps int) {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	clock := &loginClockAt{t: loginStart}
	l := newLoginLimit(clock.now)
	ref := &loginRef{events: map[string][]loginRefEvent{}}
	devices := []string{"", "device-a", "device-b", "device-c"}
	for i := 0; i < steps; i++ {
		device := devices[rng.IntN(len(devices))]
		switch op := rng.IntN(100); {
		case op < 55:
			level, left, ok := l.start(device)
			wantOK, wantLeft, wantLevel := ref.start(device, clock.t)
			if ok != wantOK || left != wantLeft || level != wantLevel {
				t.Fatalf("seed %d step %d: start(%q) = level %d left %v accepted %v, want level %d left %v accepted %v",
					seed, i, device, level, left, ok, wantLevel, wantLeft, wantOK)
			}
		case op < 70:
			l.succeed(device)
			ref.succeed(device, clock.t)
		default:
			clock.t = clock.t.Add(loginRandomStep(rng))
		}
		for _, d := range devices {
			if got, want := loginLevel(l, d), ref.level(d, clock.t); got != want {
				t.Fatalf("seed %d step %d: level(%q) = %d, want %d", seed, i, d, got, want)
			}
		}
	}
}

func TestLoginMatchesReferenceModel(t *testing.T) {
	for seed := uint64(1); seed <= 60; seed++ {
		loginRun(t, seed, 600)
	}
}

func FuzzLoginMatchesReferenceModel(f *testing.F) {
	f.Add(uint64(1))
	f.Add(uint64(42))
	f.Fuzz(func(t *testing.T, seed uint64) {
		loginRun(t, seed, 300)
	})
}
