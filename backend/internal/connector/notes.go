package connector

import (
	"fmt"
	"slices"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// Notes are written here, never copied from the app: the app's messages can carry
// rule texts and ids, and a note must not pass them on to the client.
const (
	notePartialMonth     = "The current month is partial: it stops today, so compare it only with the same part of earlier months."
	noteMoves            = "Moves between own accounts are neither income nor spending."
	noteNegativeCategory = "A negative category means money came back; it is not spending."
	noteBillsInstallment = "A card bill may already contain installments; do not add them to the future installments again."
	noteInvested         = "Invested amounts are unreliable: moves to and from liquidity may be counted as investments."
	noteUnknownWarning   = "The cash flow summary has a setup gap that is not described here; check the app's cash flow page."
	noteSyncFailed       = "The last sync failed. The data stops at %s and may be incomplete."
	noteSyncStale        = "The data is stale. It stops at %s."
	noteSyncRunning      = "A sync is running. The data stops at %s and may change."
	noteUnhealthy        = "%d connection(s) need attention; their data may be incomplete."
	noteProvisionalRate  = "Some amounts were converted from dollars with a provisional exchange rate and may still change."
	noteRulesNotImported = "The cash flow rules from the app's settings failed to import at startup and may not be applied, so figures may be wrong."
	noteSourceFailed     = "The last %s sync failed. The data stops at %s and may be incomplete."
	noteSourceStale      = "The %s data is stale. It stops at %s."
	noteSourceNever      = "The %s sync has never completed, so its data may be missing or incomplete."
	noteLotsOutdated     = "Fixed income and Tesouro deposits may be out of date, and the list of deposits may be incomplete."
	noteDepositsMissing  = "Some deposits may be missing from the list: a fixed income or Tesouro position has no deposit that counts for it, or its deposits don't add up to it."
	sourcePluggy         = "Pluggy investment"
	sourceIBKR           = "IBKR"
	dateUnknown          = "an unknown date"
	dateOnlyLayout       = "02 Jan 2006 (Brazil time)"
)

// warningTexts maps each warning code to a fixed note. Check a text against the service that
// raises its code. A code missing here gets noteUnknownWarning.
var warningTexts = map[models.CashflowWarningCode]string{
	models.CashflowWarningSalarySourceMissing:      "Salary income is not classified, so income may be understated and spending may look lower than it was.",
	models.CashflowWarningProviderSourceIncomplete: "The settings that recognise one income source are incomplete, so its income is not classified.",
	models.CashflowWarningMarketplaceSourceMissing: "Marketplace income is not classified, so income may be understated and spending may look lower than it was.",
	models.CashflowWarningConnectedSourceMissing:   "The settings that recognise money from the owner's connected accounts are missing, so some transfers may be classified wrongly.",
	models.CashflowWarningLiquidityMarkersMissing:  "No liquidity markers are set, so liquidity moves may be counted as investments.",
	models.CashflowWarningForeignAccountHeldOut:    "A connection with an account in another currency is left out of every figure, including its accounts in reais.",
	models.CashflowWarningProviderNotListed:        "The provider account is set up but its connection is inactive, so none of its rows are counted.",
	models.CashflowWarningProviderNotReady:         "A connected account is not ready yet, so none of its figures are counted.",
	models.CashflowWarningReserveMissing:           "No emergency reserve is set, so reserve figures are missing.",
	models.CashflowWarningLiquidityTickerMissing:   "Some configured liquidity tickers are missing from the latest position snapshot, so the liquidity balance leaves them out.",
	models.CashflowWarningCreditsWithoutSource:     "No recent bank credit has a source class, so income may be understated and spending may look lower than it was.",
	models.CashflowWarningAccountNeverCompleted:    "An account has no completed history yet, so its figures may be partial; a first fetch still in progress looks the same.",
	models.CashflowWarningUnparsedDates:            "Some rows have dates that cannot be read, so they are left out of every month.",
	models.CashflowWarningRuleSkipped:              "A stored description rule is not applied, so the rows it would decide keep their other categories.",
	models.CashflowWarningProviderRSUStale:         "No provider stock grant row has matched the RSU rules for 100 days or more, so the RSU figure may be out of date.",
	models.CashflowWarningProviderRateMissing:      "Dollar rows from the provider account lack an exchange rate, so they are excluded from all totals.",
	models.CashflowWarningProviderConversionOpen:   "A conversion to reais from the provider account has no matching bank credit within 5 days.",
	models.CashflowWarningProviderDoubleCount:      "A manual kind on a provider bank row can count its money twice.",
}

// summaryNotes returns the notes every cash flow result carries, then those the data adds. The
// negative-category note needs a negative month, and the bill note needs a bill.
func summaryNotes(s models.CashflowSummary, extra ...string) []string {
	if len(s.Bills) > 0 {
		extra = append(extra, noteBillsInstallment)
	}
	if s.InvestedUnreliable {
		extra = append(extra, noteInvested)
	}
	return resultNotes(s, hasNegativeCategory(s.Categories) || hasNegativeThisMonth(s.ThisMonth), extra...)
}

// resultNotes orders the notes of a cash flow result. negative must cover the figures that
// result returns, and extra holds the notes about figures only some results have.
func resultNotes(s models.CashflowSummary, negative bool, extra ...string) []string {
	notes := []string{notePartialMonth, noteMoves}
	if negative {
		notes = append(notes, noteNegativeCategory)
	}
	notes = append(notes, extra...)
	if s.RulesImport.Failed {
		notes = append(notes, noteRulesNotImported)
	}
	notes = append(notes, syncNotes(s.Status)...)
	return append(notes, warningNotes(s.Warnings)...)
}

// hasNegativeThisMonth reports whether a category is negative so far this month.
func hasNegativeThisMonth(t models.CashflowThisMonth) bool {
	for _, cat := range t.Categories {
		if cat.CurrentCents < 0 {
			return true
		}
	}
	return false
}

// hasNegativeCategory reports whether any category has a month with money returned.
func hasNegativeCategory(c models.CashflowCategories) bool {
	for _, cat := range c.Categories {
		for _, m := range cat.Months {
			if m.Cents < 0 {
				return true
			}
		}
	}
	return false
}

// syncNotes gives one note per problem in the status. A healthy status gives none.
func syncNotes(st models.CashflowStatus) []string {
	var notes []string
	if st.Failed {
		notes = append(notes, fmt.Sprintf(noteSyncFailed, stopsAt(st.DataStopsAt)))
	}
	if st.Stale {
		notes = append(notes, fmt.Sprintf(noteSyncStale, stopsAt(st.DataStopsAt)))
	}
	if st.Syncing {
		notes = append(notes, fmt.Sprintf(noteSyncRunning, stopsAt(st.DataStopsAt)))
	}
	if n := len(st.UnhealthyItems); n > 0 {
		notes = append(notes, fmt.Sprintf(noteUnhealthy, n))
	}
	return notes
}

// investmentNotes gives the notes of the investment syncs. Healthy ones give none.
func investmentNotes(st models.InvestmentSyncs) []string {
	notes := sourceNotes(sourcePluggy, st.Pluggy)
	if st.IBKR != nil {
		notes = append(notes, sourceNotes(sourceIBKR, *st.IBKR)...)
	}
	if st.LotsMayBeOutdated {
		notes = append(notes, noteLotsOutdated)
	}
	return notes
}

// sourceNotes says never completed instead of stale for a sync with no completed run.
func sourceNotes(source string, st models.SyncState) []string {
	var notes []string
	if st.LastOutcome == models.SyncFailed {
		notes = append(notes, fmt.Sprintf(noteSourceFailed, source, stopsAt(st.DataStopsAt)))
	}
	switch {
	case st.LastCompletedAt == nil:
		notes = append(notes, fmt.Sprintf(noteSourceNever, source))
	case st.Stale:
		notes = append(notes, fmt.Sprintf(noteSourceStale, source, stopsAt(st.DataStopsAt)))
	}
	return notes
}

// warningNotes returns each distinct note for the warnings, in their order.
func warningNotes(ws []models.CashflowWarning) []string {
	var notes []string
	for _, w := range ws {
		if n := warningNote(w.Code); !slices.Contains(notes, n) {
			notes = append(notes, n)
		}
	}
	return notes
}

// warningNote returns the fixed text for a code. The warning's own message is never read.
func warningNote(code models.CashflowWarningCode) string {
	if text, ok := warningTexts[code]; ok {
		return text
	}
	return noteUnknownWarning
}

// stopsAt formats the date the data stops at. The app sends a Brazil calendar day as 2006-01-02,
// so it is shown as written, with no zone conversion.
func stopsAt(s *string) string {
	if s == nil {
		return dateUnknown
	}
	d, err := time.Parse(dateLayout, *s)
	if err != nil {
		return dateUnknown
	}
	return d.Format(dateOnlyLayout)
}
