package services

import (
	"context"
	"slices"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowOwnerName  = "Fake Owner Pantry"
	cashflowOwnerStamp = "2026-12-01T00:00:00Z"
	cashflowOwnerStale = "fake-owner-missing-category"
	cashflowOwnerSpend = "FAKE TX: spend"

	cashflowOwnerKindSQL = `SELECT kind FROM cashflow_category_kinds WHERE name = ?`
	cashflowOwnerRowsSQL = `SELECT COUNT(*) FROM cashflow_category_kinds WHERE name = ?`
)

func cashflowOwnerSetup(t *testing.T) (*Service, string) {
	t.Helper()
	svc, _ := cashflowWriteSetup(t)
	if err := db.InsertCashflowOwnerCategory(svc.DB, cashflowOwnerName, cashflowOwnerStamp); err != nil {
		t.Fatalf("insert owner category: %v", err)
	}
	return svc, cashflowOwnerName
}

func TestOwnerCategoryOverrideIsAcceptedAndListed(t *testing.T) {
	svc, owner := cashflowOwnerSetup(t)
	ctx := context.Background()

	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"category":"`+owner+`"}`)); err != nil {
		t.Fatalf("patch with owner category: %v", err)
	}
	got, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
	if !ok || got.Category != owner {
		t.Fatalf("stored override = %+v, ok %v; want category %q", got, ok, owner)
	}

	cats, err := svc.cashflowOverrideCategories(ctx)
	if err != nil {
		t.Fatalf("cashflowOverrideCategories: %v", err)
	}
	if !slices.Contains(cats.Spending, owner) || slices.Contains(cats.Income, owner) {
		t.Errorf("override categories spending=%v income=%v, want owner only under spending", cats.Spending, cats.Income)
	}

	summary, err := svc.CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	if summary.Observability.OverrideCategoriesNotInSeed != 0 {
		t.Errorf("override_categories_not_in_seed = %d, want 0 for an owner category", summary.Observability.OverrideCategoriesNotInSeed)
	}
	if !slices.ContainsFunc(summary.ThisMonth.Categories, func(c models.CashflowThisMonthCategory) bool {
		return c.Category == owner && c.CurrentCents != 0
	}) {
		t.Errorf("this-month categories %+v do not include owner %q with an amount", summary.ThisMonth.Categories, owner)
	}

	// Control: a name in neither table is still counted, so the zero above is not a dead query.
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO transaction_overrides(transaction_id, category, updated_at)
		VALUES(?, ?, ?)`, cashflowWriteExchange, cashflowOwnerStale, cashflowWriteStamp); err != nil {
		t.Fatalf("insert stale override: %v", err)
	}
	summary, err = svc.CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	if summary.Observability.OverrideCategoriesNotInSeed != 1 {
		t.Errorf("override_categories_not_in_seed = %d with one stale name, want 1", summary.Observability.OverrideCategoriesNotInSeed)
	}
}

func TestOwnerCategoryRuleResolvesAgainstOwnerCategory(t *testing.T) {
	svc, owner := cashflowOwnerSetup(t)
	ctx := context.Background()

	resolved, err := db.ResolveCashflowRules(svc.DB, []config.CashflowRule{{
		ID:          "rule-owner",
		Match:       cashflowOwnerSpend,
		AccountType: config.RuleAccountBank,
		Category:    owner,
	}})
	if err != nil {
		t.Fatalf("ResolveCashflowRules with owner category: %v", err)
	}
	svc.CashflowRules = resolved

	page, err := svc.CashflowTransactions(ctx, CashflowTransactionFilter{})
	if err != nil {
		t.Fatalf("CashflowTransactions: %v", err)
	}
	for _, it := range page.Items {
		if it.ID == cashflowWriteSpendID {
			if it.Category != owner {
				t.Errorf("rule-decided row category = %q, want owner %q", it.Category, owner)
			}
			return
		}
	}
	t.Fatalf("row %s missing from transactions", cashflowWriteSpendID)
}

func TestOwnerCategoryAddedToSeedAsIncomeMovesMisfitOverrideToReview(t *testing.T) {
	svc, owner := cashflowOwnerSetup(t)
	ctx := context.Background()

	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"category":"`+owner+`"}`)); err != nil {
		t.Fatalf("patch with owner category: %v", err)
	}

	// The seed loader inserts this row in production; the owner table keeps its row.
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO cashflow_categories(name, kind) VALUES(?, 'income')`, owner); err != nil {
		t.Fatalf("add owner name to seed as income: %v", err)
	}

	var n int
	var kind string
	if err := svc.DB.QueryRowContext(ctx, cashflowOwnerRowsSQL, owner).Scan(&n); err != nil || n != 1 {
		t.Fatalf("kinds view rows for name = %d, %v; want exactly 1", n, err)
	}
	if err := svc.DB.QueryRowContext(ctx, cashflowOwnerKindSQL, owner).Scan(&kind); err != nil || kind != kindIncome {
		t.Fatalf("kinds view kind = %q, %v; want income (seed wins)", kind, err)
	}

	cats, err := svc.cashflowOverrideCategories(ctx)
	if err != nil {
		t.Fatalf("cashflowOverrideCategories: %v", err)
	}
	if slices.Contains(cats.Spending, owner) || !slices.Contains(cats.Income, owner) {
		t.Errorf("override categories spending=%v income=%v, want owner only under income", cats.Spending, cats.Income)
	}

	review, err := svc.CashflowReview(ctx, "", 1, 50)
	if err != nil {
		t.Fatalf("CashflowReview: %v", err)
	}
	for _, it := range review.Items {
		if it.ID == cashflowWriteSpendID {
			return
		}
	}
	t.Errorf("row %s with a misfit owner override is not in To Review", cashflowWriteSpendID)
}
