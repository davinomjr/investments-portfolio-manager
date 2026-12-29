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
	noteInvested         = "Invested amounts are unreliable: the cost or value of some positions is missing."
	noteUnknownWarning   = "The cash flow summary has a setup gap that is not described here; check the app's cash flow page."
	noteSyncFailed       = "The last sync failed. The data stops at %s and may be incomplete."
	noteSyncStale        = "The data is stale. It stops at %s."
	noteSyncRunning      = "A sync is running. The data stops at %s and may change."
	noteUnhealthy        = "%d connection(s) need attention; their data may be incomplete."
	dateUnknown          = "an unknown date"
	dateTimeLayout       = "02 Jan 2006 15:04 (Brazil time)"
	dateOnlyLayout       = "02 Jan 2006 (Brazil time)"
)

// warningTexts maps each warning code to a fixed note. A code missing here gets noteUnknownWarning.
var warningTexts = map[models.CashflowWarningCode]string{
	models.CashflowWarningSalarySourceMissing:      "No salary source is set, so income may be understated.",
	models.CashflowWarningProviderSourceIncomplete: "A bank connection's source is incomplete, so its figures may be partial.",
	models.CashflowWarningMarketplaceSourceMissing: "No marketplace source is set, so those sales may be missing.",
	models.CashflowWarningConnectedSourceMissing:   "A connected source is not set, so its figures may be missing.",
	models.CashflowWarningLiquidityMarkersMissing:  "Liquidity markers are missing, so the liquidity figures may be partial.",
	models.CashflowWarningForeignAccountHeldOut:    "A foreign account is left out of these totals.",
	models.CashflowWarningProviderNotListed:        "A bank connection is not listed, so its data is missing.",
	models.CashflowWarningProviderNotReady:         "A bank connection is not ready, so its data may be partial.",
	models.CashflowWarningReserveMissing:           "No reserve is set, so the reserve figure is missing.",
	models.CashflowWarningLiquidityTickerMissing:   "A liquidity ticker is missing, so that position is not counted.",
	models.CashflowWarningCreditsWithoutSource:     "Some recent credits have no source, so income may be understated.",
	models.CashflowWarningAccountNeverCompleted:    "An account's history never finished loading, so its figures may be partial.",
	models.CashflowWarningUnparsedDates:            "Some rows have dates that could not be read, so they are left out of months.",
	models.CashflowWarningRuleSkipped:              "A description rule was skipped, so some rows keep their earlier category.",
	models.CashflowWarningProviderRSUStale:         "A stock grant value is old, so its figure may be out of date.",
	models.CashflowWarningProviderRateMissing:      "A currency rate is missing, so some foreign amounts are not converted.",
	models.CashflowWarningProviderConversionOpen:   "A currency conversion has no matching row, so its amounts may be off.",
	models.CashflowWarningProviderDoubleCount:      "A transaction may be counted twice across sources.",
}

// summaryNotes returns the notes every cash flow result carries, then those the status and warnings add.
func summaryNotes(s models.CashflowSummary) []string {
	notes := []string{notePartialMonth, noteMoves, noteNegativeCategory, noteBillsInstallment}
	if s.InvestedUnreliable {
		notes = append(notes, noteInvested)
	}
	notes = append(notes, syncNotes(s.Status)...)
	return append(notes, warningNotes(s.Warnings)...)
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

// stopsAt formats the date the data stops at in Brazil time. The app sends an instant or a calendar
// date; an instant is shown in UTC-3, so one just after midnight UTC is still the day before.
func stopsAt(s *string) string {
	if s == nil {
		return dateUnknown
	}
	if t, err := time.Parse(time.RFC3339, *s); err == nil {
		return t.In(brt).Format(dateTimeLayout)
	}
	if d, err := time.Parse(dateLayout, *s); err == nil {
		return d.Format(dateOnlyLayout)
	}
	return dateUnknown
}
