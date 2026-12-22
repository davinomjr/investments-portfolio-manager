package services

import "time"

const (
	cashflowMonthLayout = "2006-01"
	cashflowDayLayout   = "2006-01-02"
)

// cashflowMonthCoverage says how many accounts have history in a month and whether
// that month can be trusted in full.
type cashflowMonthCoverage struct {
	Month                            string
	Full                             bool
	AccountsCovered, AccountsInScope int
}

// HistoryCompleteAt is ignored on purpose: a refetch in progress clears it while the history is still usable.
func (d cashflowData) monthCoverage(month string) cashflowMonthCoverage {
	first := month + "-01"
	last := cashflowLastDay(month)
	out := cashflowMonthCoverage{Month: month, AccountsInScope: len(d.Accounts)}
	partial := false
	for _, a := range d.Accounts {
		if a.FirstDate == "" || a.FirstDate > last {
			continue
		}
		out.AccountsCovered++
		if a.FirstDate > first || a.HistoryFirstCompleteAt == "" {
			partial = true
		}
	}
	out.Full = month < cashflowMonthOf(d.Today) && out.AccountsCovered > 0 && !partial
	return out
}

func (d cashflowData) fullMonths() []string {
	earliest := ""
	for _, a := range d.Accounts {
		if a.FirstDate != "" && (earliest == "" || a.FirstDate < earliest) {
			earliest = a.FirstDate
		}
	}
	start := cashflowMonthOf(earliest)
	end := cashflowAddMonths(cashflowMonthOf(d.Today), -1)
	// A malformed bound maps to "", which AddMonths keeps at "", so the loop would never end.
	if start == "" || end == "" {
		return nil
	}
	var out []string
	for m := start; m <= end; m = cashflowAddMonths(m, 1) {
		if d.monthCoverage(m).Full {
			out = append(out, m)
		}
	}
	return out
}

// cashflowAddMonths moves a YYYY-MM month by n months. An unparseable month gives "".
func cashflowAddMonths(month string, n int) string {
	t, err := time.Parse(cashflowMonthLayout, month)
	if err != nil {
		return ""
	}
	return t.AddDate(0, n, 0).Format(cashflowMonthLayout)
}

// cashflowMonthOf returns the YYYY-MM part of a YYYY-MM-DD date. An unparseable date gives "".
func cashflowMonthOf(date string) string {
	t, err := time.Parse(cashflowDayLayout, date)
	if err != nil {
		return ""
	}
	return t.Format(cashflowMonthLayout)
}

// cashflowLastDay returns the last day of a YYYY-MM month as YYYY-MM-DD.
// An unparseable month gives "".
func cashflowLastDay(month string) string {
	t, err := time.Parse(cashflowMonthLayout, month)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 1, -1).Format(cashflowDayLayout)
}
