package cashflowfake

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Pluggy category ids the review rows use, from the cash flow seed.
const (
	catGenericTransfer = "05000000"
	catExchange        = "05050000"
	catBankFees        = "16000000"
)

const (
	// Source class the accounts sync writes for a transfer to an own account
	// at an institution that is not connected. Set by SQL, as in other scenarios.
	sourceOwnElsewhere = "own_elsewhere"
	setSourceClassSQL  = `UPDATE transactions SET source_class = ? WHERE id = ?`
	insertOverrideSQL  = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, reviewed) VALUES(?, '', ?, 1)`

	// Above the 100-row page size, so the queue has a second page.
	reviewTransferCount = 110
	reviewTransferIDFmt = "fake-tx-review-transfer-%03d"
	reviewTransferLabel = "transfer marker %03d"
	reviewTransferBase  = int64(-5000)
	reviewTransferStep  = int64(-100)

	reviewDaySpan   = 28
	reviewAmountCts = int64(-435000)
	reviewDay       = 15
	reviewSubCents  = int64(2990)
	reviewSubDay    = 7
	reviewBillCents = int64(215075)
	reviewBillDay   = 10

	reviewAmountMarker  = "large transfer marker"
	reviewSubMarker     = "FAKE SUBSCRIPTION MARKER"
	reviewBillMarker    = "FAKE BILL PAYMENT MARKER"
	reviewUncatLabel    = "unmapped purchase marker"
	reviewExchangeLabel = "exchange marker"
	reviewOwnLabel      = "own account marker"
	reviewReviewedLabel = "reviewed transfer marker"
	reviewIDAmount      = "fake-tx-review-amount"
	reviewIDUncat       = "fake-tx-review-uncategorized"
	reviewIDExchange    = "fake-tx-review-exchange"
	reviewIDOwn         = "fake-tx-review-own-elsewhere"
	reviewIDReviewed    = "fake-tx-review-reviewed"
	reviewIDSub         = "fake-tx-review-subscription"
	reviewIDBill        = "fake-tx-review-bill-bank"
	reviewIDBillCard    = "fake-tx-review-bill-card"
)

// reviewRow is one fake transaction the review scenario inserts. day is the
// day of the last full month, and cents is signed as stored on its account.
type reviewRow struct {
	id, account, typ, category, label, sourceClass string
	day                                            int
	cents                                          int64
}

// addReview inserts rows that the To Review queue lists under each reason,
// plus the rows the page and search tests look for. Every row is dated in the
// last full month, so the result does not depend on the day it is run.
func addReview(ctx context.Context, database *sql.DB, now time.Time) error {
	today := now.In(brt)
	lastFull := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, brt)
	stamp := now.UTC().Format(stampFormatRFC)

	rows := []reviewRow{
		{id: reviewIDAmount, account: fakeAccBank, typ: debitType, category: catGenericTransfer, label: reviewAmountMarker, day: reviewDay, cents: reviewAmountCts},
		{id: reviewIDUncat, account: fakeAccBank, typ: debitType, category: "", label: reviewUncatLabel, day: 3, cents: -8000},
		{id: reviewIDExchange, account: fakeAccBank, typ: debitType, category: catExchange, label: reviewExchangeLabel, day: 18, cents: -50000},
		{id: reviewIDOwn, account: fakeAccBank, typ: debitType, category: "", label: reviewOwnLabel, sourceClass: sourceOwnElsewhere, day: 21, cents: -30000},
		{id: reviewIDReviewed, account: fakeAccBank, typ: debitType, category: catGenericTransfer, label: reviewReviewedLabel, day: 24, cents: -12000},
		{id: reviewIDSub, account: fakeAccCard, typ: debitType, category: catBankFees, label: reviewSubMarker, day: reviewSubDay, cents: reviewSubCents},
		{id: reviewIDBill, account: fakeAccBank, typ: debitType, category: catGenericTransfer, label: reviewBillMarker, day: reviewBillDay, cents: -reviewBillCents},
		{id: reviewIDBillCard, account: fakeAccCard, typ: creditType, category: catCardPayment, label: reviewBillMarker, day: reviewBillDay, cents: -reviewBillCents},
	}
	for i := range reviewTransferCount {
		rows = append(rows, reviewRow{
			id:       fmt.Sprintf(reviewTransferIDFmt, i+1),
			account:  fakeAccBank,
			typ:      debitType,
			category: catGenericTransfer,
			label:    fmt.Sprintf(reviewTransferLabel, i+1),
			day:      i%reviewDaySpan + 1,
			cents:    reviewTransferBase + int64(i)*reviewTransferStep,
		})
	}

	h := &buildHelper{}
	for _, r := range rows {
		date := time.Date(lastFull.Year(), lastFull.Month(), r.day, 0, 0, 0, 0, brt)
		row := testfixture.Row{
			ID:               r.id,
			AccountID:        r.account,
			Date:             date.Format(time.DateOnly),
			Description:      testfixture.Description(r.label),
			Amount:           float64(r.cents) / centsPerUnit,
			Type:             r.typ,
			Status:           txStatusPosted,
			PluggyCategoryID: r.category,
		}
		if err := testfixture.InsertTransaction(h, database, row); err != nil {
			return fmt.Errorf("cashflowfake: insert review row: %w", err)
		}
		if r.sourceClass != "" {
			if _, err := database.ExecContext(ctx, setSourceClassSQL, r.sourceClass, r.id); err != nil {
				return fmt.Errorf("cashflowfake: set review source class: %w", err)
			}
		}
	}
	if _, err := database.ExecContext(ctx, insertOverrideSQL, reviewIDReviewed, stamp); err != nil {
		return fmt.Errorf("cashflowfake: insert review override: %w", err)
	}
	return nil
}
