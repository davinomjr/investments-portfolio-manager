package services

import (
	"context"
	"encoding/json"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// noAmountFixture seeds the oracle accounts and marks some rows with a foreign currency and no
// account amount, so they have no reais amount. A dollar row of a BRL account is the case the design
// keeps in To Review.
func noAmountFixture(t *testing.T) *Service {
	t.Helper()
	svc := cashflowOracleSeed(t, []cashflowOracleRow{
		{ID: "na-eur-committed", Account: "a", Date: "2026-12-30", Status: txStatusPending, Type: txTypeDebit, Cents: -5000, CategoryID: "10000000", Desc: "ovl shop eur"},
		{ID: "na-eur-posted", Account: "a", Date: "2026-12-10", Type: txTypeDebit, Cents: -4000, CategoryID: "10000000", Desc: "ovl shop eur posted"},
		{ID: "na-usd", Account: "a", Date: "2026-12-11", Type: txTypeDebit, Cents: -3000, CategoryID: "10000000", Desc: "plain dollar"},
		{ID: "na-brl-control", Account: "a", Date: "2026-12-12", Type: txTypeDebit, Cents: -1000, CategoryID: "10000000", Desc: "ovl shop bread"},
	})
	currencies := map[string]string{"na-eur-committed": "EUR", "na-eur-posted": "EUR", "na-usd": "USD"}
	for id, cur := range currencies {
		if _, err := svc.DB.ExecContext(context.Background(), `UPDATE transactions SET currency = ? WHERE id = ?`, cur, id); err != nil {
			t.Fatalf("set currency of %s: %v", id, err)
		}
	}
	cashflowBaselineSetRules(t, svc, []config.CashflowRule{
		{ID: "ovl_shop", Match: "ovl shop", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Category: "Groceries"},
	})
	if _, err := svc.DB.ExecContext(context.Background(), `INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind) VALUES('na-eur-committed', '', '2026-12-01T00:00:00Z', 'income')`); err != nil {
		t.Fatalf("seed kind override: %v", err)
	}
	return svc
}

func noAmountByID(rows []cashflowClassified) map[string]cashflowClassified {
	out := map[string]cashflowClassified{}
	for _, r := range rows {
		out[r.Input.Row.ID] = r
	}
	return out
}

// The raw sums skip the rows with no reais amount, so conservation holds. Removing that skip makes it fail.
func TestCashflowNoAmountConservationSkipsOnBothSides(t *testing.T) {
	svc := noAmountFixture(t)
	d, rows := cashflowBaselineClassify(t, svc)
	_ = d
	raw, err := svc.cashflowRawSums(context.Background())
	if err != nil {
		t.Fatalf("cashflowRawSums: %v", err)
	}
	if err := cashflowConservation(rows, raw); err != nil {
		t.Fatalf("conservation with no-amount rows: %v", err)
	}
	withRaw := 0
	for _, s := range raw {
		withRaw += s.Rows
	}
	classified := 0
	for _, s := range cashflowClassifiedSums(rows) {
		classified += s.Rows
	}
	if withRaw != classified {
		t.Fatalf("raw rows = %d, classified rows = %d: the no-amount rows must be out of both", withRaw, classified)
	}
	if n := cashflowObservabilityFromRows(d, rows).RowsWithoutReaisAmount; n != 3 {
		t.Errorf("RowsWithoutReaisAmount = %d, want 3", n)
	}
}

func TestCashflowNoAmountSearchForZeroDoesNotMatch(t *testing.T) {
	svc := noAmountFixture(t)
	d, rows := cashflowBaselineClassify(t, svc)
	items, total := cashflowSearchRows(d, rows, []string{"0"}, 1, 100)
	for _, item := range items {
		if item.ID == "na-usd" || item.ID == "na-eur-posted" || item.ID == "na-eur-committed" {
			t.Errorf("search for 0 matched a row with no reais amount")
		}
	}
	if total == 0 {
		t.Log("no counted row has amount zero; search returned nothing, the exclusion is still checked")
	}
}

// w-4: a foreign row with a manual kind, a matching rule and a committed status is in no total.
func TestCashflowEuroRowWithKindRuleAndCommittedIsInNoTotal(t *testing.T) {
	svc := noAmountFixture(t)
	_, rows := cashflowBaselineClassify(t, svc)
	by := noAmountByID(rows)

	row := by["na-eur-committed"]
	if !row.Result.NoAmount || row.Result.Bucket != bucketNotCounted || row.Result.Cents != 0 || row.Result.RuleID != "" {
		t.Fatalf("euro row = %+v, want no amount, not counted, zero cents, no rule", row.Result)
	}
	control := by["na-brl-control"]
	if control.Result.RuleID != "ovl_shop" {
		t.Fatalf("control row RuleID = %q: the rule must decide a row with a reais amount", control.Result.RuleID)
	}

	var without []cashflowClassified
	for _, r := range rows {
		if r.Input.Row.ID != "na-eur-committed" {
			without = append(without, r)
		}
	}
	withTotals := cashflowBucketTotals(rows)
	withoutTotals := cashflowBucketTotals(without)
	for month, buckets := range withoutTotals {
		for bucket, cents := range buckets {
			if withTotals[month][bucket] != cents {
				t.Errorf("month %s bucket %s: %d with the euro row, %d without", month, bucket, withTotals[month][bucket], cents)
			}
		}
	}
	for month, buckets := range withTotals {
		for bucket, cents := range buckets {
			if withoutTotals[month][bucket] != cents {
				t.Errorf("month %s bucket %s differs by the euro row", month, bucket)
			}
		}
	}
}

func TestCashflowNoAmountWriteSide(t *testing.T) {
	svc := noAmountFixture(t)
	ctx := context.Background()
	kindPatch := func(body string) CashflowOverridePatch {
		p, err := ParseCashflowOverridePatch([]byte(body))
		if err != nil {
			t.Fatalf("parse %s: %v", body, err)
		}
		return p
	}

	tests := []struct {
		name    string
		id      string
		body    string
		wantErr error
	}{
		{name: "kind refused on a foreign row", id: "na-eur-posted", body: `{"kind":"income"}`, wantErr: errOverrideNoAmount},
		{name: "move type refused on a dollar row", id: "na-usd", body: `{"move_type":"own_transfer"}`, wantErr: errOverrideNoAmount},
		{name: "dollar row without amount cannot be reviewed", id: "na-usd", body: `{"reviewed":true}`, wantErr: errOverrideNoAmountReview},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.PatchCashflowOverride(ctx, tt.id, kindPatch(tt.body))
			if err != tt.wantErr {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}

	_, rows := cashflowBaselineClassify(t, svc)
	before := cashflowReviewCounts(rows, map[string]bool{}).Total
	if _, err := svc.PatchCashflowOverride(ctx, "na-eur-posted", kindPatch(`{"reviewed":true}`)); err != nil {
		t.Fatalf("reviewed on a foreign row: %v", err)
	}
	_, rows = cashflowBaselineClassify(t, svc)
	after := cashflowReviewCounts(rows, map[string]bool{}).Total
	if after != before-1 {
		t.Errorf("review total %d -> %d, want one fewer after reviewed", before, after)
	}
	if _, err := svc.PatchCashflowOverride(ctx, "na-eur-posted", kindPatch(`{"kind":null}`)); err != nil {
		t.Errorf("clearing a kind on a foreign row must be allowed: %v", err)
	}
}

// Set kinds on a row with no amount are refused in the pure check too; clearing is allowed.
func TestCashflowRefuseNoAmountPatch(t *testing.T) {
	eur := cashflowInput{Row: cashflowRow{Currency: "EUR", Type: txTypeDebit, Status: txStatusPosted, Date: "2026-12-10"}, AccountType: accountTypeBank, AccountCurrency: "BRL", Today: noAmountToday}
	usd := eur
	usd.Row.Currency = "USD"
	reais := eur
	reais.Row.Currency = "BRL"
	reais.Row.Amount = -10
	kind := cashflowPatch[string]{Set: true, Value: kindIncome}
	clearKind := cashflowPatch[string]{Set: true, Null: true}
	reviewed := cashflowPatch[bool]{Set: true, Value: true}
	tests := []struct {
		name string
		in   cashflowInput
		p    cashflowOverridePatch
		want error
	}{
		{"kind on foreign row", eur, cashflowOverridePatch{Kind: kind}, errOverrideNoAmount},
		{"clearing kind on foreign row", eur, cashflowOverridePatch{Kind: clearKind}, nil},
		{"reviewed on foreign row", eur, cashflowOverridePatch{Reviewed: reviewed}, nil},
		{"reviewed on dollar row", usd, cashflowOverridePatch{Reviewed: reviewed}, errOverrideNoAmountReview},
		{"kind on reais row", reais, cashflowOverridePatch{Kind: kind}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := cashflowRefuseNoAmountPatch(tt.in, tt.p); err != tt.want {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

// The API view writes cents as null for a row with no reais amount, and as a number otherwise.
func TestCashflowNoAmountJSONIsNull(t *testing.T) {
	svc := noAmountFixture(t)
	_, rows := cashflowBaselineClassify(t, svc)
	for _, r := range rows {
		b, err := json.Marshal(cashflowTransactionView(r, cashflowAccount{}))
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		switch r.Input.Row.ID {
		case "na-usd":
			if v, ok := m["cents"]; !ok || v != nil {
				t.Errorf("no-amount cents = %v, want null", v)
			}
		case "na-brl-control":
			if v, ok := m["cents"].(float64); !ok || v != -1000 {
				t.Errorf("counted cents = %v, want -1000", m["cents"])
			}
		}
	}
}
