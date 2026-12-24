package services

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

func noAmountRowByID(t *testing.T, svc *Service, id string) cashflowClassified {
	t.Helper()
	_, rows := cashflowBaselineClassify(t, svc)
	row, ok := noAmountByID(rows)[id]
	if !ok {
		t.Fatalf("row %s not classified", id)
	}
	return row
}

func noAmountReviewed(row cashflowClassified) bool {
	return row.Input.Override != nil && row.Input.Override.Reviewed != nil && *row.Input.Override.Reviewed
}

// A dollar row with no amount in reais stays in To Review after any accepted patch, and never carries a
// reviewed mark. An euro row, a currency the page does not convert, may be reviewed by a month change.
func TestCashflowDollarRowNoAmountStaysInReviewAfterEveryAcceptedPatch(t *testing.T) {
	bodies := []string{
		`{"month_offset":1}`,
		`{"month_offset":-1}`,
		`{"month_offset":null}`,
		`{"category":"Groceries"}`,
		`{"category":null}`,
		`{"kind":null}`,
		`{"reviewed":false}`,
		`{"reviewed":null}`,
		`{"month_offset":1,"reviewed":null}`,
	}
	for _, id := range []string{"na-usd"} {
		for _, body := range bodies {
			t.Run(id+" "+body, func(t *testing.T) {
				svc := noAmountFixture(t)
				p, err := ParseCashflowOverridePatch([]byte(body))
				if err != nil {
					t.Fatalf("parse %s: %v", body, err)
				}
				if _, err := svc.PatchCashflowOverride(context.Background(), id, p); err != nil {
					return // refused: nothing to check
				}
				row := noAmountRowByID(t, svc, id)
				if !cashflowInReview(row, map[string]bool{}) {
					t.Fatalf("%s left To Review after %s", id, body)
				}
				if noAmountReviewed(row) {
					t.Fatalf("%s carries a reviewed mark after %s", id, body)
				}
			})
		}
	}
}

func TestCashflowDollarRowReviewedStoredEarlierStaysInReview(t *testing.T) {
	svc := noAmountFixture(t)
	if _, err := svc.DB.ExecContext(context.Background(),
		`INSERT INTO transaction_overrides(transaction_id, category, updated_at, reviewed) VALUES('na-usd', '', '2026-12-01T00:00:00Z', 1)`); err != nil {
		t.Fatalf("seed reviewed mark: %v", err)
	}
	row := noAmountRowByID(t, svc, "na-usd")
	if !cashflowInReview(row, map[string]bool{}) {
		t.Fatal("a dollar row with a stored reviewed mark left To Review")
	}
}

func TestCashflowUnsupportedCurrencyNoAmountMayBeReviewedByMonthChange(t *testing.T) {
	svc := noAmountFixture(t)
	p, err := ParseCashflowOverridePatch([]byte(`{"month_offset":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PatchCashflowOverride(context.Background(), "na-eur-posted", p); err != nil {
		t.Fatalf("month change on a euro row: %v", err)
	}
	row := noAmountRowByID(t, svc, "na-eur-posted")
	if !noAmountReviewed(row) {
		t.Fatal("a euro row with no amount was not marked reviewed by a month change")
	}
	if cashflowInReview(row, map[string]bool{}) {
		t.Fatal("a reviewed euro row with no amount is still in To Review")
	}
}

// A rule can't decide a row with no amount in reais: the preview says why, and the save refuses it and
// keeps the row's reviewed mark.
func TestCashflowRuleRefusesNoAmountRow(t *testing.T) {
	ctx := context.Background()
	draft := func(id string) CashflowRuleDraft {
		return CashflowRuleDraft{
			Match:            "plain dollar",
			AccountType:      config.RuleAccountBank,
			Class:            classSpending,
			ClassSet:         true,
			Category:         "Groceries",
			CategorySet:      true,
			TransactionID:    id,
			TransactionIDSet: true,
		}
	}

	t.Run("preview gives the reason", func(t *testing.T) {
		svc := noAmountFixture(t)
		out, err := svc.PreviewCashflowRule(ctx, draft("na-usd"), CashflowRulePreviewFilter{Page: 1, PageSize: 100})
		if err != nil {
			t.Fatalf("preview: %v", err)
		}
		if out.TransactionReason == nil || *out.TransactionReason != cashflowBlockNoAmount {
			t.Fatalf("transaction_reason = %v, want %q", out.TransactionReason, cashflowBlockNoAmount)
		}
		if out.TransactionDecided == nil || *out.TransactionDecided {
			t.Fatalf("transaction_decided = %v, want false", out.TransactionDecided)
		}
	})

	t.Run("save refuses and keeps the reviewed mark", func(t *testing.T) {
		svc := noAmountFixture(t)
		mark, err := ParseCashflowOverridePatch([]byte(`{"reviewed":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.PatchCashflowOverride(ctx, "na-eur-posted", mark); err != nil {
			t.Fatalf("reviewed on a euro row: %v", err)
		}
		if _, err := svc.CreateCashflowRule(ctx, draft("na-eur-posted")); err != errRuleNotDecided {
			t.Fatalf("create err = %v, want %v", err, errRuleNotDecided)
		}
		if !noAmountReviewed(noAmountRowByID(t, svc, "na-eur-posted")) {
			t.Fatal("refused save erased the reviewed mark")
		}
		var rules int
		if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM cashflow_rules WHERE "match" = 'plain dollar'`).Scan(&rules); err != nil || rules != 0 {
			t.Fatalf("rules written for a refused save: %d (err %v)", rules, err)
		}
	})
}

// dropHoldOut runs the raw sums query without its hold-out clause, so an item with a dollar account
// reaches the loop. The loop is what is under test; the hold-out is covered elsewhere.
type dropHoldOut struct{ db *sql.DB }

func (q dropHoldOut) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if i := strings.Index(query, "AND (a.item_id = ?"); i >= 0 {
		// The clause that was cut holds the last placeholder, the active item id.
		query = query[:i]
		args = args[:len(args)-1]
	}
	return q.db.QueryContext(ctx, query, args...)
}

func (q dropHoldOut) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return q.db.QueryRowContext(ctx, query, args...)
}

// The raw sums take a reais row at its own amount, even in an account in dollars with an account amount.
// Using the account amount there gives -999.99 * 100 instead of -10 * 100.
func TestCashflowRawSumsUseOwnAmountForReaisRowInDollarAccount(t *testing.T) {
	svc := noAmountFixture(t)
	ctx := context.Background()
	// A reais row of its own in a dollar account, moved from the BRL control row.
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO accounts (id, item_id, type, currency, synced_at, history_complete_at)
		VALUES ('acc-usd', ?, 'BANK', 'USD', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z')`, cashflowOracleItem); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, `UPDATE transactions SET account_id = 'acc-usd', date = '2026-12-10', amount = -10,
		amount_account_currency = -999.99, currency = 'BRL' WHERE id = 'na-brl-control'`); err != nil {
		t.Fatalf("move control row: %v", err)
	}
	raw, err := svc.cashflowRawSumsOn(ctx, dropHoldOut{svc.DB}, providerState{})
	if err != nil {
		t.Fatalf("cashflowRawSumsOn: %v", err)
	}
	got := raw[cashflowAccountMonth{AccountID: "acc-usd", Month: "2026-12"}].Cents
	if got != -1000 {
		t.Fatalf("raw cents = %d, want the row's own -1000", got)
	}
}
