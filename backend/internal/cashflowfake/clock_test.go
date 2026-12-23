package cashflowfake

import "time"

// testFixedToday is a day that is not the real clock's day, for tests that
// need a known month. Its last day is later than it, so due-now has a day.
const testFixedToday = "2026-11-10"

// testToday is the BRT calendar day on the real clock, the clock the API and
// the sync read. It is computed at call time so the tests follow the month
// they run in.
func testToday() string {
	return time.Now().In(brt).Format(time.DateOnly)
}
