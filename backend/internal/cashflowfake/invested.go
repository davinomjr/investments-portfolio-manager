package cashflowfake

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// The invested scenario adds rows to the current month: one more than a page
// of Put In rows, so the list pages, and one Taken Out redemption, so both
// directions exist. A past full month gets one redemption too, so its list
// has both directions. Every current-month row is dated on or before today.
const (
	investedPutInCount = 101
	investedPutInCents = int64(-10000)
	investedOutCents   = int64(45000)
	investedPutInIDFmt = "fake-tx-invested-in-%04d"
	investedPutInLabel = "fake investment top-up"
	investedOutID      = "fake-tx-invested-out"
	investedOutLastID  = "fake-tx-invested-out-last"
	investedOutLabel   = "fake investment redemption"
)

// addInvested inserts the Put In and Taken Out rows into the current month,
// and a Taken Out row into the last full month.
// Each Put In row lands on a day from the first to today, so none is later than today.
func addInvested(ctx context.Context, database *sql.DB, now time.Time) error {
	today := now.In(brt)
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, brt)
	lastFull := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, brt)
	span := today.Day()

	h := &buildHelper{}
	for i := range investedPutInCount {
		date := first.AddDate(0, 0, i%span)
		row := testfixture.Row{
			ID:               fmt.Sprintf(investedPutInIDFmt, i+1),
			AccountID:        fakeAccBank,
			Date:             date.Format(time.DateOnly),
			Description:      testfixture.Description(investedPutInLabel),
			Amount:           float64(investedPutInCents) / centsPerUnit,
			Type:             debitType,
			Status:           txStatusPosted,
			PluggyCategoryID: catInvestment,
		}
		if err := testfixture.InsertTransaction(h, database, row); err != nil {
			return fmt.Errorf("cashflowfake: insert invested put in row: %w", err)
		}
	}

	row := testfixture.Row{
		ID:               investedOutID,
		AccountID:        fakeAccBank,
		Date:             first.Format(time.DateOnly),
		Description:      testfixture.Description(investedOutLabel),
		Amount:           float64(investedOutCents) / centsPerUnit,
		Type:             creditType,
		Status:           txStatusPosted,
		PluggyCategoryID: catInvestment,
	}
	if err := testfixture.InsertTransaction(h, database, row); err != nil {
		return fmt.Errorf("cashflowfake: insert invested taken out row: %w", err)
	}

	last := testfixture.Row{
		ID:               investedOutLastID,
		AccountID:        fakeAccBank,
		Date:             lastFull.Format(time.DateOnly),
		Description:      testfixture.Description(investedOutLabel),
		Amount:           float64(investedOutCents) / centsPerUnit,
		Type:             creditType,
		Status:           txStatusPosted,
		PluggyCategoryID: catInvestment,
	}
	if err := testfixture.InsertTransaction(h, database, last); err != nil {
		return fmt.Errorf("cashflowfake: insert invested last month taken out row: %w", err)
	}
	return nil
}
