package cashflowfake

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// The income scenario adds income to this month and to the last full month: salary, RSU and
// other income, a debit that an income edit turns into negative income, and a row dated next
// month that is moved back into this month. A pending row dated after today stays committed
// under any override, so the moved row is posted and its kind is set to income. A leisure debit
// with an income kind and no category override lands in the other-categories group. Rows this
// month are dated on the first, so none is later than today.
const (
	incomeSalaryCat    = "01010000"
	incomeOtherCat     = "01000000"
	incomeSourceSalary = "salary"
	incomeSourceRSU    = "rsu"
	incomeSourceOther  = "other_income"
	incomeOtherName    = "Other income"
	incomeSalaryCents  = int64(500000)
	incomeRSUCents     = int64(100000)
	incomeOtherCents   = int64(30000)
	incomeNegCents     = int64(-5000)
	incomeLeisureCents = int64(-4000)
	incomeMovedCents   = int64(20000)
	incomeLastSalaryID = "fake-tx-income-last-salary"
	incomeLastRSUID    = "fake-tx-income-last-rsu"
	incomeSalaryID     = "fake-tx-income-salary"
	incomeRSUID        = "fake-tx-income-rsu"
	incomeOtherID      = "fake-tx-income-other"
	incomeNegID        = "fake-tx-income-negative"
	incomeLeisureID    = "fake-tx-income-leisure"
	incomeMovedID      = "fake-tx-income-moved"
	incomeOverrideSQL  = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind, month_offset) VALUES(?, ?, ?, ?, ?)`
	incomeKindIncome   = "income"
)

// addIncome inserts the income rows of the scenario.
func addIncome(ctx context.Context, database *sql.DB, now time.Time) error {
	today := now.In(brt)
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, brt)
	lastFull := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, brt)
	nextFirst := first.AddDate(0, 1, 0)
	stamp := now.UTC().Format(stampFormatRFC)

	rows := []struct {
		row      testfixture.Row
		source   string
		override string
		kind     bool
		offset   int
	}{
		{row: incomeRow(incomeSalaryID, first, creditType, incomeSalaryCents, incomeSalaryCat, txStatusPosted, "fake salary deposit"), source: incomeSourceSalary},
		{row: incomeRow(incomeRSUID, first, creditType, incomeRSUCents, incomeOtherCat, txStatusPosted, "fake rsu vest"), source: incomeSourceRSU},
		{row: incomeRow(incomeOtherID, first, creditType, incomeOtherCents, incomeOtherCat, txStatusPosted, "fake marketplace payout"), source: incomeSourceOther},
		{row: incomeRow(incomeNegID, first, debitType, incomeNegCents, incomeOtherCat, txStatusPosted, "fake income reversal"), override: incomeOtherName, kind: true},
		{row: incomeRow(incomeLeisureID, first, debitType, incomeLeisureCents, catLeisure, txStatusPosted, "fake leisure income"), kind: true},
		{row: incomeRow(incomeMovedID, nextFirst, creditType, incomeMovedCents, incomeOtherCat, txStatusPosted, "fake next month payout"), source: incomeSourceOther, override: incomeOtherName, kind: true, offset: -1},
		{row: incomeRow(incomeLastSalaryID, lastFull.AddDate(0, 0, 4), creditType, incomeSalaryCents, incomeSalaryCat, txStatusPosted, "fake last month salary"), source: incomeSourceSalary},
		{row: incomeRow(incomeLastRSUID, lastFull.AddDate(0, 0, 5), creditType, incomeRSUCents, incomeOtherCat, txStatusPosted, "fake last month rsu"), source: incomeSourceRSU},
	}
	h := &buildHelper{}
	for _, r := range rows {
		if err := testfixture.InsertTransaction(h, database, r.row); err != nil {
			return fmt.Errorf("cashflowfake: insert income row: %w", err)
		}
		if r.source != "" {
			if _, err := database.ExecContext(ctx, setSourceClassSQL, r.source, r.row.ID); err != nil {
				return fmt.Errorf("cashflowfake: set income source: %w", err)
			}
		}
		if r.override != "" || r.kind || r.offset != 0 {
			if _, err := database.ExecContext(ctx, incomeOverrideSQL, r.row.ID, r.override, stamp, kindArg(r.kind), r.offset); err != nil {
				return fmt.Errorf("cashflowfake: set income override: %w", err)
			}
		}
	}
	return nil
}

// kindArg is NULL for a row with no kind, so the override keeps the row untyped.
func kindArg(kind bool) any {
	if kind {
		return incomeKindIncome
	}
	return nil
}

func incomeRow(id string, date time.Time, typ string, cents int64, category, status, label string) testfixture.Row {
	return testfixture.Row{
		ID:               id,
		AccountID:        fakeAccBank,
		Date:             date.Format(time.DateOnly),
		Description:      testfixture.Description(label),
		Amount:           float64(cents) / centsPerUnit,
		Type:             typ,
		Status:           status,
		PluggyCategoryID: category,
	}
}
