package services

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

// Fake data only: every description comes from cashflowOracleDescription.
// The baseline is the classifier's full result per row, compared on every run.

// updateCashflowBaseline rewrites the baseline file from the current classifier.
var updateCashflowBaseline = flag.Bool("update-cashflow-baseline", false, "rewrite testdata/cashflow_baseline.json from the current classifier")

const cashflowBaselineFile = "testdata/cashflow_baseline.json"

// cashflowBaselineLine is one row's full result on the page path. The JSON names are the file's contract.
type cashflowBaselineLine struct {
	ID             string `json:"id"`
	Bucket         string `json:"bucket"`
	Sub            string `json:"sub"`
	Category       string `json:"category"`
	ReviewReason   string `json:"review_reason"`
	InReview       bool   `json:"in_review"`
	QueueReason    string `json:"queue_reason"`
	RuleID         string `json:"rule_id"`
	EffectiveMonth string `json:"effective_month"`
	EffectiveDate  string `json:"effective_date"`
	Cents          int64  `json:"cents"`
}

// cashflowBaselineRows is the fake dataset, in no particular order: the loader sorts by date and id.
func cashflowBaselineRows() []cashflowOracleRow {
	return []cashflowOracleRow{
		{ID: "overlap_shop", Account: "a", Date: "2026-11-03", Type: txTypeDebit, Cents: -2500, CategoryID: "10000000", Desc: "ovl shop bread"},
		{ID: "overlap_cafe", Account: "a", Date: "2026-11-04", Type: txTypeDebit, Cents: -1800, CategoryID: "11000000", Desc: "ovl cafe espresso"},
		{ID: "trailing_space_match", Account: "a", Date: "2026-11-05", Type: txTypeDebit, Cents: -4200, CategoryID: "19000000", Desc: "trip m fuel"},
		{ID: "trailing_space_twin", Account: "a", Date: "2026-11-06", Type: txTypeDebit, Cents: -3100, CategoryID: "19000000", Desc: "trip mx tolls"},
		{ID: "invest_marker", Account: "a", Date: "2026-11-07", Type: txTypeDebit, Cents: -9000, CategoryID: "03000000", Desc: "fundo aplicacao " + cashflowOracleMarker},
		{ID: "card_payment_bank", Account: "a", Date: "2026-11-08", Type: txTypeDebit, Cents: -5000, CategoryID: "05100000", Desc: "issuer c bill payment"},
		{ID: "kind_override", Account: "a", Date: "2026-11-09", Type: txTypeDebit, Cents: -1000, CategoryID: "11000000", Desc: "ovl cafe kind override",
			Override: &cashflowOracleOverride{Category: "Travel", Kind: cashflowBaselineKind(kindSpending)}},
		{ID: "category_fits", Account: "a", Date: "2026-11-10", Type: txTypeDebit, Cents: -1200, CategoryID: "11000000", Desc: "ovl cafe groceries override",
			Override: &cashflowOracleOverride{Category: "Groceries"}},
		{ID: "category_misfit", Account: "a", Date: "2026-11-11", Type: txTypeDebit, Cents: -1300, CategoryID: "11000000", Desc: "ovl cafe salary override",
			Override: &cashflowOracleOverride{Category: "Salary"}},
		{ID: "month_offset", Account: "a", Date: "2026-11-12", Type: txTypeDebit, Cents: -1400, CategoryID: "11000000", Desc: "ovl cafe month shift",
			Override: &cashflowOracleOverride{MonthOffset: cashflowBaselineInt(1)}},
		{ID: "reviewed_only", Account: "a", Date: "2026-11-13", Type: txTypeDebit, Cents: -1500, CategoryID: "11000000", Desc: "ovl cafe reviewed",
			Override: &cashflowOracleOverride{}},
		{ID: "committed_future", Account: "a", Date: "2026-12-20", Status: txStatusPending, Type: txTypeDebit, Cents: -700, CategoryID: "11000000", Desc: "ovl cafe future"},
		{ID: "identity_salary", Account: "a", Date: "2026-11-01", Type: txTypeCredit, Cents: 507000, CategoryID: "01010000", Source: sourceSalary, Desc: "ovl salary deposit"},
		{ID: "identity_rsu", Account: "a", Date: "2026-11-02", Type: txTypeCredit, Cents: 200000, CategoryID: "01000000", Source: sourceRSU, Desc: "ovl rsu vest"},
		{ID: "identity_other_income", Account: "a", Date: "2026-11-14", Type: txTypeCredit, Cents: 10000, CategoryID: "01000000", Source: sourceOtherIncome, Desc: "ovl marketplace payout"},
		{ID: "identity_provider_w", Account: "a", Date: "2026-11-15", Type: txTypeDebit, Cents: -30000, CategoryID: "03000000", Source: sourceProviderOut, Desc: "ovl provider withdrawal"},
		{ID: "identity_own_account", Account: "a", Date: "2026-11-16", Type: txTypeDebit, Cents: -20000, CategoryID: "05000000", Source: sourceOwnConnected, Desc: "ovl own account move"},
		{ID: "card_rule", Account: "c", Date: "2026-11-17", Type: txTypeDebit, Cents: 4321, CategoryID: "08000000", Desc: "merchant m coffee"},
		{ID: "card_plain", Account: "c", Date: "2026-11-18", Type: txTypeDebit, Cents: 1999, CategoryID: "08000000", Desc: "plain card purchase"},
		{ID: "unmapped_plain", Account: "a", Date: "2026-11-19", Type: txTypeDebit, Cents: -1500, CategoryID: "00000000", Desc: "plain unmapped debit"},
	}
}

// cashflowBaselineReviewedIDs are the rows whose override holds only the reviewed mark.
func cashflowBaselineReviewedIDs() []string {
	return []string{"reviewed_only"}
}

// cashflowBaselineRules is the rule list in configured order. The first matching rule wins.
func cashflowBaselineRules() []config.CashflowRule {
	return []config.CashflowRule{
		{ID: "ovl_shop", Match: "ovl shop", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Category: "Groceries"},
		{ID: "ovl_any", Match: "ovl", AccountType: config.RuleAccountBank, Category: "Eating Out"},
		{ID: "trip_space", Match: "trip m ", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Category: "Travel"},
		{ID: "inv_fund", Match: "fundo aplicacao", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Class: classInvestmentMove},
		{ID: "bill_pay", Match: "issuer c bill", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Class: classCardPayment},
		{ID: "card_shop", Match: "merchant m", AccountType: config.RuleAccountCredit, Direction: config.RuleDirectionDebit, Category: "Shopping"},
	}
}

// cashflowBaselineSeedRows seeds the fake rows and reviewed marks, with no rules set.
func cashflowBaselineSeedRows(t *testing.T) *Service {
	t.Helper()
	svc := cashflowOracleSeed(t, cashflowBaselineRows())
	for _, id := range cashflowBaselineReviewedIDs() {
		if _, err := svc.DB.ExecContext(context.Background(), `UPDATE transaction_overrides SET reviewed = 1 WHERE transaction_id = ?`, id); err != nil {
			t.Fatalf("mark %s reviewed: %v", id, err)
		}
	}
	return svc
}

// cashflowBaselineSetRules resolves rules against the seed and sets them on the service.
func cashflowBaselineSetRules(t *testing.T, svc *Service, rules []config.CashflowRule) {
	t.Helper()
	resolved, err := db.ResolveCashflowRules(svc.DB, rules)
	if err != nil {
		t.Fatalf("ResolveCashflowRules: %v", err)
	}
	svc.CashflowRules = resolved
}

// cashflowBaselineClassify runs the page's path: load the rows, then classify each one.
func cashflowBaselineClassify(t *testing.T, svc *Service) (cashflowData, []cashflowClassified) {
	t.Helper()
	d, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	return d, d.classifyAll()
}

// cashflowBaselineLines turns classified rows into their full results. The queue uses the seed categories as the page does.
func cashflowBaselineLines(rows []cashflowClassified, seed map[string]bool) []cashflowBaselineLine {
	out := make([]cashflowBaselineLine, 0, len(rows))
	for _, c := range rows {
		r := c.Result
		out = append(out, cashflowBaselineLine{
			ID:             c.Input.Row.ID,
			Bucket:         string(r.Bucket),
			Sub:            r.Sub,
			Category:       r.Category,
			ReviewReason:   r.ReviewReason,
			InReview:       cashflowInReview(c, seed),
			QueueReason:    cashflowReviewReason(c),
			RuleID:         r.RuleID,
			EffectiveMonth: r.EffectiveMonth,
			EffectiveDate:  r.EffectiveDate,
			Cents:          r.Cents,
		})
	}
	return out
}

func cashflowBaselineCompare(t *testing.T, got, want []cashflowBaselineLine) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("rows = %d, baseline has %d", len(got), len(want))
	}
	for i := range want {
		if reflect.DeepEqual(got[i], want[i]) {
			continue
		}
		g, _ := json.Marshal(got[i])
		w, _ := json.Marshal(want[i])
		t.Errorf("row %s changed:\n got  %s\n want %s", want[i].ID, g, w)
	}
}

func readCashflowBaseline(t *testing.T) []cashflowBaselineLine {
	t.Helper()
	b, err := os.ReadFile(cashflowBaselineFile)
	if err != nil {
		t.Fatalf("read %s (record it with -update-cashflow-baseline): %v", cashflowBaselineFile, err)
	}
	var want []cashflowBaselineLine
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatalf("parse %s: %v", cashflowBaselineFile, err)
	}
	return want
}

func writeCashflowBaseline(t *testing.T, got []cashflowBaselineLine) {
	t.Helper()
	b, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatalf("marshal baseline: %v", err)
	}
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		t.Fatalf("create testdata: %v", err)
	}
	if err := os.WriteFile(cashflowBaselineFile, append(b, '\n'), 0o644); err != nil {
		t.Fatalf("write %s: %v", cashflowBaselineFile, err)
	}
	t.Logf("wrote %d rows to %s", len(got), cashflowBaselineFile)
}

// cashflowBaselineCheckSituations fails when a case the baseline must cover does not occur,
// so a fixture change cannot pass with the situation silently gone.
func cashflowBaselineCheckSituations(t *testing.T, rows []cashflowClassified) {
	t.Helper()
	byID := map[string]cashflowClassified{}
	for _, c := range rows {
		byID[c.Input.Row.ID] = c
	}
	rules := map[string]config.CashflowRule{}
	order := map[string]int{}
	for i, r := range cashflowBaselineRules() {
		rules[r.ID] = r
		order[r.ID] = i
	}
	at := func(id string) cashflowClassified {
		c, ok := byID[id]
		if !ok {
			t.Fatalf("baseline row %s missing", id)
		}
		return c
	}
	text := func(c cashflowClassified) string { return cashflowFold(c.Input.Row.Description) }
	matches := func(c cashflowClassified, ruleID string) bool {
		return strings.Contains(text(c), cashflowFold(rules[ruleID].Match))
	}
	expect := func(id, what string, ok bool) {
		if !ok {
			t.Errorf("%s: situation does not occur: %s", id, what)
		}
	}

	shop, cafe := at("overlap_shop"), at("overlap_cafe")
	expect("overlap_shop", "two rules match and the earlier one is listed first",
		matches(shop, "ovl_shop") && matches(shop, "ovl_any") && order["ovl_shop"] < order["ovl_any"] &&
			shop.Result.RuleID == "ovl_shop" && shop.Result.Category == "Groceries")
	expect("overlap_cafe", "only the later rule matches", !matches(cafe, "ovl_shop") && cafe.Result.RuleID == "ovl_any")

	trip, twin := at("trailing_space_match"), at("trailing_space_twin")
	expect("trailing_space_match", "trailing-space rule matches its row", matches(trip, "trip_space") && trip.Result.RuleID == "trip_space")
	expect("trailing_space_twin", "twin has the text without the space, so the trailing space blocks the rule",
		strings.Contains(text(twin), "trip m") && !matches(twin, "trip_space") && twin.Result.RuleID == "" && twin.Result.Category == "Transportation")

	fits, misfit := at("category_fits"), at("category_misfit")
	expect("category_fits", "category-only override that fits the rule's result is kept",
		matches(fits, "ovl_any") && fits.Result.RuleID == "ovl_any" && fits.Result.Category == "Groceries")
	expect("category_misfit", "category-only override that does not fit is dropped for the rule's category",
		matches(misfit, "ovl_any") && misfit.Result.RuleID == "ovl_any" && misfit.Result.Category == "Eating Out")

	kind := at("kind_override")
	expect("kind_override", "kind override on a rule-matched row skips the rule",
		matches(kind, "ovl_any") && kind.Input.Override != nil && kind.Input.Override.Kind != nil && kind.Result.RuleID == "")

	inv := at("invest_marker")
	expect("invest_marker", "investment_move rule with a liquidity marker is liquidity in",
		inv.Result.RuleID == "inv_fund" && inv.Result.Bucket == bucketMove && inv.Result.Sub == subLiquidityIn &&
			strings.Contains(text(inv), cashflowFold(cashflowOracleMarker)))

	bill := at("card_payment_bank")
	expect("card_payment_bank", "card-payment rule on a bank debit is a card payment move",
		bill.Result.RuleID == "bill_pay" && bill.Result.Bucket == bucketMove && bill.Result.Sub == subCardPayment)

	for _, id := range []string{"identity_salary", "identity_rsu", "identity_other_income", "identity_provider_w", "identity_own_account"} {
		c := at(id)
		expect(id, "identity row whose text a rule matches is skipped by the rule",
			matches(c, "ovl_any") && c.Result.RuleID == "")
	}

	future := at("committed_future")
	expect("committed_future", "committed row whose text a rule matches is skipped by the rule",
		matches(future, "ovl_any") && future.Input.Row.Date > cashflowOracleToday.Format(cashflowDayLayout) &&
			future.Result.Bucket == bucketCommitted && future.Result.RuleID == "")

	offset := at("month_offset")
	expect("month_offset", "month offset alone keeps the rule", offset.Result.RuleID == "ovl_any" && offset.Result.EffectiveMonth == "2026-12")

	reviewed := at("reviewed_only")
	expect("reviewed_only", "reviewed mark alone keeps the rule",
		reviewed.Result.RuleID == "ovl_any" && reviewed.Input.Override != nil &&
			reviewed.Input.Override.Reviewed != nil && *reviewed.Input.Override.Reviewed)

	card := at("card_rule")
	expect("card_rule", "card rule matches a credit account", card.Result.RuleID == "card_shop" && card.Result.Category == "Shopping")
}

// TestCashflowBaselineSituationsOccur fails if the fixture stops covering a required case.
func TestCashflowBaselineSituationsOccur(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineSetRules(t, svc, cashflowBaselineRules())
	_, rows := cashflowBaselineClassify(t, svc)
	cashflowBaselineCheckSituations(t, rows)
}

// TestCashflowBaselineMatchesFile compares every row's full result with testdata/cashflow_baseline.json.
// Run with -update-cashflow-baseline only when a change is meant to move the recorded results.
func TestCashflowBaselineMatchesFile(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineSetRules(t, svc, cashflowBaselineRules())
	d, rows := cashflowBaselineClassify(t, svc)
	got := cashflowBaselineLines(rows, d.SeedCategories)
	if *updateCashflowBaseline {
		writeCashflowBaseline(t, got)
		return
	}
	cashflowBaselineCompare(t, got, readCashflowBaseline(t))
}

func cashflowBaselineKind(kind string) *string { return &kind }

func cashflowBaselineInt(v int) *int { return &v }
