package services

import (
	"sort"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// Thresholds of the provider account's notices. An RSU match is stale at 100 days; a conversion waits 5 days for
// its bank credit and is looked at only once it is older than that.
const (
	providerRSUStaleDays       = 100
	providerConversionWaitDays = 5
)

// providerWarningMessages are fixed texts: a warning names no marker, id, description or amount.
const (
	providerRSUStaleMsg       = "No RSU marker has matched a provider account row for 100 days, so the markers may be out of date."
	providerRateMissingMsg    = "Some provider dollar rows have no exchange rate yet, so they are left out of every figure."
	providerConversionOpenMsg = "Some provider conversions to reais have no bank credit of the same amount within 5 days."
	providerDoubleCountMsg    = "Some bank rows from the provider account have a manual kind that counts their money twice."
)

// cashflowProviderWarnings is pure. It reports nothing while the provider account is not active: its rows are then in
// no figure. Each warning carries only a count where it has one.
func cashflowProviderWarnings(d cashflowData, rows []cashflowClassified) []models.CashflowWarning {
	if d.ActiveItem == "" {
		return nil
	}
	out := []models.CashflowWarning{}
	if providerRSUStale(d, rows) {
		out = append(out, models.CashflowWarning{Code: models.CashflowWarningProviderRSUStale, Message: providerRSUStaleMsg})
	}
	if n := providerRateMissingRows(rows); n > 0 {
		out = append(out, models.CashflowWarning{Code: models.CashflowWarningProviderRateMissing, Message: providerRateMissingMsg, Count: &n})
	}
	if n := providerUnmatchedConversions(d.Today, rows); n > 0 {
		out = append(out, models.CashflowWarning{Code: models.CashflowWarningProviderConversionOpen, Message: providerConversionOpenMsg, Count: &n})
	}
	if n := providerDoubleCountRows(rows); n > 0 {
		out = append(out, models.CashflowWarning{Code: models.CashflowWarningProviderDoubleCount, Message: providerDoubleCountMsg, Count: &n})
	}
	return out
}

// providerRSUStale reports whether no provider row has matched an RSU marker for the stale window. With no match at
// all it is stale too. A last match dated after today is not stale.
func providerRSUStale(d cashflowData, rows []cashflowClassified) bool {
	today, err := time.Parse(cashflowDayLayout, d.Today)
	if err != nil {
		return false
	}
	last := ""
	for _, r := range rows {
		in := r.Input
		if !in.Provider || !providerRSURow(in.AccountCurrency, in.Row.Currency, in.Row.Type, in.Row.Description, d.ProviderRSUMarkers) {
			continue
		}
		if in.Row.Date > last {
			last = in.Row.Date
		}
	}
	if last == "" {
		return true
	}
	lastDay, err := time.Parse(cashflowDayLayout, last)
	if err != nil {
		return true
	}
	return int(today.Sub(lastDay)/(24*time.Hour)) >= providerRSUStaleDays
}

// providerRateMissingRows counts the provider dollar rows that have no usable rate. Their reason is set by the
// no-amount path, which takes no kind, so the stored reason is the classified one.
func providerRateMissingRows(rows []cashflowClassified) int {
	n := 0
	for _, r := range rows {
		if r.Input.Provider && r.Result.ReviewReason == reasonExchangeRateMissing {
			n++
		}
	}
	return n
}

// providerConversionCredit is a bank credit in reais that a conversion can be matched to.
type providerConversionCredit struct {
	day   time.Time
	cents int64
	used  bool
}

// providerUnmatchedConversions counts conversions to reais that have no bank credit of the same amount within the
// wait, one credit per conversion. Conversions are matched in date order, so a conversion takes the first free
// credit. Only a conversion inside bank history and older than the wait is counted.
func providerUnmatchedConversions(today string, rows []cashflowClassified) int {
	now, err := time.Parse(cashflowDayLayout, today)
	if err != nil {
		return 0
	}
	var bankFirst time.Time
	var credits []providerConversionCredit
	type conversion struct {
		day   time.Time
		cents int64
	}
	var conversions []conversion
	for _, r := range rows {
		in := r.Input
		day, err := time.Parse(cashflowDayLayout, in.Row.Date)
		if err != nil || in.AccountType != accountTypeBank {
			continue
		}
		if !in.Provider && currencyOrDefault(in.AccountCurrency) == defaultCurrency {
			if bankFirst.IsZero() || day.Before(bankFirst) {
				bankFirst = day
			}
			if in.Row.Type == txTypeCredit {
				if cents, ok := cashflowReaisCents(in.AccountCurrency, in.Row); ok {
					credits = append(credits, providerConversionCredit{day: day, cents: abs64(cents)})
				}
			}
			continue
		}
		if in.Provider && in.AccountCurrency != "" && in.AccountCurrency != defaultCurrency && in.Row.Currency == defaultCurrency {
			if cents, ok := cashflowReaisCents(in.AccountCurrency, in.Row); ok {
				conversions = append(conversions, conversion{day: day, cents: abs64(cents)})
			}
		}
	}
	sort.SliceStable(conversions, func(i, j int) bool { return conversions[i].day.Before(conversions[j].day) })
	wait := time.Duration(providerConversionWaitDays) * 24 * time.Hour
	open := 0
	for _, c := range conversions {
		matched := false
		for i := range credits {
			cr := &credits[i]
			if cr.used || cr.cents != c.cents {
				continue
			}
			if gap := cr.day.Sub(c.day); gap <= wait && gap >= -wait {
				cr.used, matched = true, true
				break
			}
		}
		eligible := !c.day.Before(bankFirst) && now.Sub(c.day) > wait
		if !matched && eligible && !bankFirst.IsZero() {
			open++
		}
	}
	return open
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// providerDoubleCountRow is a provider-side bank row whose manual kind counts its money a second time, because the
// provider account already counts it. Only an own transfer or an untyped move leaves it alone. A category-only edit
// sets no kind, so it is not counted.
func providerDoubleCountRow(in cashflowInput) bool {
	if !cashflowKindOverridden(in) || !cashflowProviderSideRow(in) {
		return false
	}
	if *in.Override.Kind == kindMove && (in.Override.MoveType == "" || in.Override.MoveType == subOwnTransfer) {
		return false
	}
	return true
}

// providerDoubleCountRows counts the rows providerDoubleCountRow takes. The drill-down filter uses the same predicate.
func providerDoubleCountRows(rows []cashflowClassified) int {
	n := 0
	for _, r := range rows {
		if providerDoubleCountRow(r.Input) {
			n++
		}
	}
	return n
}
