package cashflowfake

import "time"

// testToday is the BRT calendar day on the real clock, the clock the API and
// the sync read. It is computed at call time so the tests follow the month
// they run in.
func testToday() string {
	return time.Now().In(brt).Format(time.DateOnly)
}
