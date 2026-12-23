package services

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowRuleReviewIncomeSQL = `SELECT name FROM cashflow_categories WHERE kind = 'income' ORDER BY name LIMIT 1`
	cashflowRuleReviewRawSQL    = `SELECT category, month_offset, kind, reviewed, move_type FROM transaction_overrides WHERE transaction_id = ?`
	cashflowRuleReviewOwnSQL    = `UPDATE transactions SET own_transfer = 1 WHERE id = ?`
	cashflowRuleReviewDeleteSQL = `DELETE FROM transactions WHERE id = ?`
	cashflowRuleReviewMoveSQL   = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed, move_type)
		VALUES(?, '', ?, 1, 'move', 1, 'own_transfer')`
)

// cashflowRuleReviewRaw reads the override row as stored, with its move type, so a cleared column is visible.
type cashflowRuleReviewRaw struct {
	Exists   bool
	Category string
	Month    sql.NullInt64
	Kind     sql.NullString
	Reviewed sql.NullInt64
	MoveType sql.NullString
}

func cashflowRuleReviewRead(t *testing.T, svc *Service, id string) cashflowRuleReviewRaw {
	t.Helper()
	var r cashflowRuleReviewRaw
	err := svc.DB.QueryRowContext(context.Background(), cashflowRuleReviewRawSQL, id).
		Scan(&r.Category, &r.Month, &r.Kind, &r.Reviewed, &r.MoveType)
	if errors.Is(err, sql.ErrNoRows) {
		return r
	}
	if err != nil {
		t.Fatalf("read override %s: %v", id, err)
	}
	r.Exists = true
	return r
}

// A row changed by a sync between the request and the lock must be judged as it is in the lock.
func TestCreateCashflowRuleRereadsRowUnderLock(t *testing.T) {
	changes := []struct {
		name  string
		apply func(t *testing.T, svc *Service)
		want  error
	}{
		{"own transfer set", func(t *testing.T, svc *Service) {
			mustExecRule(t, svc, cashflowRuleReviewOwnSQL, cashflowWriteSpendID)
		}, errRuleNotDecided},
		{"description changed", func(t *testing.T, svc *Service) {
			// A sync that rewrites the text is modelled as the row coming back with new text, through the fixture helper.
			mustExecRule(t, svc, cashflowRuleReviewDeleteSQL, cashflowWriteSpendID)
			cashflowLoadTx(t, svc, testfixture.Row{ID: cashflowWriteSpendID, AccountID: cashflowWriteBankID, Date: "2026-12-10", Description: testfixture.Description("changed text"), Amount: -50, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: cashflowWriteClassID(t, svc, classSpending)}, "")
		}, errRuleNotDecided},
		{"row deleted", func(t *testing.T, svc *Service) {
			mustExecRule(t, svc, cashflowRuleReviewDeleteSQL, cashflowWriteSpendID)
		}, ErrCashflowTransactionNotFound},
	}
	for _, tt := range changes {
		t.Run(tt.name, func(t *testing.T) {
			svc, spendName := cashflowRuleSetup(t)
			body := cashflowRuleBody(t, map[string]any{
				"match": testfixture.Description("spend"), "account_type": "BANK",
				"result": map[string]any{"category": spendName}, "transaction_id": cashflowWriteSpendID,
			})
			hook := func() { tt.apply(t, svc) }
			_, err := svc.createCashflowRule(context.Background(), cashflowRuleParse(t, body), hook)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			// The change itself is the sync's; the save must add nothing and clear nothing.
			if n := cashflowRuleCount(t, svc); n != 0 {
				t.Fatalf("rules written: %d", n)
			}
			if tt.want == errRuleNotDecided {
				if r := cashflowRuleReviewRead(t, svc, cashflowWriteSpendID); !r.Exists || r.Category != spendName || r.Reviewed.Int64 != 1 {
					t.Fatalf("manual edit cleared by a refused save: %+v", r)
				}
			}
			if tt.want == ErrCashflowTransactionNotFound {
				if r := cashflowRuleReviewRead(t, svc, cashflowWriteSpendID); !r.Exists {
					t.Fatal("an orphan override was written for a deleted row")
				}
			}
		})
	}
}

// A save clears a row that was moved by hand. Absent month_offset keeps the stored offset; zero or null
// removes it, and a row left with nothing is deleted.
func TestCreateCashflowRuleClearsMoveOverrideMonthRules(t *testing.T) {
	tests := []struct {
		name      string
		month     map[string]any
		wantRow   bool
		wantMonth sql.NullInt64
	}{
		{"absent keeps the month", nil, true, sql.NullInt64{Int64: 1, Valid: true}},
		{"same month sent", map[string]any{"month_offset": 1}, true, sql.NullInt64{Int64: 1, Valid: true}},
		{"zero clears", map[string]any{"month_offset": 0}, false, sql.NullInt64{}},
		{"null clears", map[string]any{"month_offset": nil}, false, sql.NullInt64{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, spendName := cashflowWriteSetup(t)
			mustExecRule(t, svc, cashflowRuleReviewMoveSQL, cashflowWriteSpendID, cashflowWriteStamp)
			fields := map[string]any{
				"match": testfixture.Description("spend"), "account_type": "BANK",
				"result": map[string]any{"category": spendName}, "transaction_id": cashflowWriteSpendID,
			}
			for k, v := range tt.month {
				fields[k] = v
			}
			if _, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, fields))); err != nil {
				t.Fatalf("create: %v", err)
			}
			r := cashflowRuleReviewRead(t, svc, cashflowWriteSpendID)
			if r.Exists != tt.wantRow {
				t.Fatalf("override row exists = %v, want %v (%+v)", r.Exists, tt.wantRow, r)
			}
			if !r.Exists {
				return
			}
			if r.Kind.Valid || r.Reviewed.Valid || r.MoveType.Valid || r.Category != "" {
				t.Fatalf("move edit not cleared: %+v", r)
			}
			if r.Month != tt.wantMonth {
				t.Fatalf("month = %+v, want %+v", r.Month, tt.wantMonth)
			}
		})
	}
}

// Shapes the form does not offer are refused, whatever the result, and nothing is written.
func TestCreateCashflowRuleRefusesUnofferedShapes(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	var incomeName string
	if err := svc.DB.QueryRowContext(context.Background(), cashflowRuleReviewIncomeSQL).Scan(&incomeName); err != nil {
		t.Fatalf("income category: %v", err)
	}
	match := testfixture.Description("spend")
	tests := []struct {
		name   string
		fields map[string]any
	}{
		{"bare investment move", map[string]any{"account_type": "BANK", "direction": "debit", "result": map[string]any{"class": "investment_move"}}},
		{"exchange class", map[string]any{"account_type": "BANK", "result": map[string]any{"class": "exchange"}}},
		{"income with no direction", map[string]any{"account_type": "BANK", "result": map[string]any{"category": incomeName}}},
		{"income on money out", map[string]any{"account_type": "BANK", "direction": "debit", "result": map[string]any{"category": incomeName}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := cashflowRuleState(t, svc)
			fields := map[string]any{"match": match}
			for k, v := range tt.fields {
				fields[k] = v
			}
			_, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, fields)))
			if !errors.Is(err, errRuleInvalid) {
				t.Fatalf("err = %v, want invalid rule", err)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("refused shape wrote something")
			}
		})
	}
}

// Each invalid field is refused by the validator on its own.
func TestCreateCashflowRuleInvalidFieldsRefused(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	match := testfixture.Description("spend")
	tests := []struct {
		name   string
		fields map[string]any
	}{
		{"account_type", map[string]any{"account_type": "FAKE ACCOUNT", "result": map[string]any{"category": spendName}}},
		{"direction", map[string]any{"account_type": "BANK", "direction": "sideways", "result": map[string]any{"category": spendName}}},
		{"class", map[string]any{"account_type": "BANK", "result": map[string]any{"class": "not_a_class"}}},
		{"move_type", map[string]any{"account_type": "BANK", "result": map[string]any{"class": "same_person_transfer", "move_type": "bogus"}}},
		{"move_type without its class", map[string]any{"account_type": "BANK", "result": map[string]any{"category": spendName, "move_type": "investment"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := cashflowRuleState(t, svc)
			fields := map[string]any{"match": match}
			for k, v := range tt.fields {
				fields[k] = v
			}
			_, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, fields)))
			if !errors.Is(err, errRuleInvalid) {
				t.Fatalf("err = %v, want invalid rule", err)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("refused field wrote something")
			}
		})
	}
}

// A newer rule with a transaction takes the row over an older rule that also matches it.
func TestCreateCashflowRuleNewerOverOlderForRow(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	match := testfixture.Description("spend")
	older, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName},
	})))
	if err != nil {
		t.Fatalf("older: %v", err)
	}
	newer, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName}, "transaction_id": cashflowWriteSpendID,
	})))
	if err != nil {
		t.Fatalf("newer with transaction: %v", err)
	}
	if got := cashflowRuleChkRow(t, svc, cashflowWriteSpendID).Result.RuleID; got != newer.Rule.ID || got == older.Rule.ID {
		t.Fatalf("row decided by %q, want the newer %q", got, newer.Rule.ID)
	}
}

func cashflowRuleCount(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), cashflowRuleCreateSQL).Scan(&n); err != nil {
		t.Fatalf("count rules: %v", err)
	}
	return n
}

func mustExecRule(t *testing.T, svc *Service, q string, args ...any) {
	t.Helper()
	if _, err := svc.DB.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("exec: %v", err)
	}
}
