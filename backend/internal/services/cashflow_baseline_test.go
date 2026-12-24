package services

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

// Fake data only: every description comes from cashflowOracleDescription.
// The baseline is the classifier's full result per row, compared on every run.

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

		// Edits on a card-payment-class text: a category that does not fit the rule's move result.
		{ID: "edit_bill_groceries", Account: "a", Date: "2026-11-20", Type: txTypeDebit, Cents: -800, CategoryID: "11000000", Desc: "issuer c bill groceries",
			Override: &cashflowOracleOverride{Category: "Groceries"}},
		// Edits on a generic-transfer row that the ovl rule matches.
		{ID: "ovl_cat_only", Account: "a", Date: "2026-11-21", Type: txTypeDebit, Cents: -900, CategoryID: "05000000", Desc: "ovl generic cat only",
			Override: &cashflowOracleOverride{Category: "Groceries"}},
		{ID: "ovl_kind_cat", Account: "a", Date: "2026-11-22", Type: txTypeDebit, Cents: -950, CategoryID: "05000000", Desc: "ovl generic kind cat",
			Override: &cashflowOracleOverride{Category: "Groceries", Kind: cashflowBaselineKind(kindSpending)}},
		{ID: "ovl_kind_only", Account: "a", Date: "2026-11-23", Type: txTypeDebit, Cents: -970, CategoryID: "05000000", Desc: "ovl generic kind only",
			Override: &cashflowOracleOverride{Kind: cashflowBaselineKind(kindSpending)}},
		// A category that the seed no longer has, on a row the ovl rule matches.
		{ID: "vanished_edit", Account: "a", Date: "2026-11-24", Type: txTypeDebit, Cents: -1100, CategoryID: "11000000", Desc: "ovl vanished category",
			Override: &cashflowOracleOverride{Category: "Retired Tag"}},
		// Rule scope: a credit whose text matches a debit-only rule, a card row with a bank rule's text,
		// and a credit that a credit-only rule matches.
		{ID: "scope_credit_debit_rule", Account: "a", Date: "2026-11-25", Type: txTypeCredit, Cents: 450, CategoryID: "19000000", Desc: "trip m refund"},
		{ID: "scope_card_bank_text", Account: "c", Date: "2026-11-26", Type: txTypeDebit, Cents: 2750, CategoryID: "08000000", Desc: "ovl card purchase"},
		{ID: "scope_credit_only_rule", Account: "a", Date: "2026-11-27", Type: txTypeCredit, Cents: 600, CategoryID: "00000000", Desc: "refund shop cashback"},
		// Own-account rows of the other kinds, each with text the ovl rule matches.
		{ID: "own_elsewhere", Account: "a", Date: "2026-11-28", Type: txTypeDebit, Cents: -5000, CategoryID: "05000000", Source: sourceOwnElsewhere, Desc: "ovl own elsewhere"},
		{ID: "own_flag", Account: "a", Date: "2026-11-29", Type: txTypeDebit, Cents: -6000, CategoryID: "05000000", OwnFlag: true, Desc: "ovl own flag move"},
		{ID: "own_same_person", Account: "a", Date: "2026-11-30", Type: txTypeDebit, Cents: -7000, CategoryID: "04000000", Desc: "ovl same person move"},
		// Flagged under the cash rule: one unreviewed and one reviewed.
		{ID: "cash_open", Account: "a", Date: "2026-12-01", Type: txTypeDebit, Cents: -2000, CategoryID: "05020000", Desc: "cash deposit atm open"},
		{ID: "cash_reviewed", Account: "a", Date: "2026-12-02", Type: txTypeDebit, Cents: -2100, CategoryID: "05020000", Desc: "cash deposit atm reviewed",
			Override: &cashflowOracleOverride{}},
		// Mixed case and accents in the rule text.
		{ID: "accent_match", Account: "a", Date: "2026-12-03", Type: txTypeDebit, Cents: -3300, CategoryID: "00000000", Desc: "Café Lúcia padaria"},
	}
}

// cashflowBaselineReviewedIDs are the rows whose override holds only the reviewed mark.
func cashflowBaselineReviewedIDs() []string {
	return []string{"reviewed_only", "cash_reviewed"}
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
		{ID: "credit_refund", Match: "refund shop", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionCredit, Category: "Shopping"},
		{ID: "cash_move", Match: "cash deposit", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Class: classCashTransfer},
		{ID: "acc_lucia", Match: "Café Lúcia", AccountType: config.RuleAccountBank, Category: "Eating Out"},
	}
}

// cashflowBaselineSeedRows seeds the fake rows and reviewed marks, with no rules set.
// The app stores NULL for "not reviewed", so the seed helper's 0 is cleared first.
func cashflowBaselineSeedRows(t *testing.T) *Service {
	t.Helper()
	svc := cashflowOracleSeed(t, cashflowBaselineRows())
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE transaction_overrides SET reviewed = NULL WHERE reviewed = 0`); err != nil {
		t.Fatalf("clear reviewed zeros: %v", err)
	}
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

// cashflowBaselineCheckSituations asserts the inputs of each case: the edit, the rule text, the
// rule's scope and whether an edit fits the seed. It never asserts a result, so a later change to
// the classifier cannot silence a case; the baseline file holds the results.
func cashflowBaselineCheckSituations(t *testing.T, d cashflowData, rows []cashflowClassified) {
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
	// editCategory is the stored category, or "" when the edit names none.
	editCategory := func(c cashflowClassified) string {
		if c.Input.Override == nil {
			return ""
		}
		return c.Input.Override.Category
	}
	hasKind := func(c cashflowClassified) bool {
		return c.Input.Override != nil && c.Input.Override.Kind != nil
	}

	shop, cafe := at("overlap_shop"), at("overlap_cafe")
	expect("overlap_shop", "two rules match and the earlier one is listed first",
		matches(shop, "ovl_shop") && matches(shop, "ovl_any") && order["ovl_shop"] < order["ovl_any"])
	expect("overlap_cafe", "only the later rule matches", !matches(cafe, "ovl_shop") && matches(cafe, "ovl_any"))

	trip, twin := at("trailing_space_match"), at("trailing_space_twin")
	expect("trailing_space_match", "the trailing-space rule matches its row",
		matches(trip, "trip_space") && strings.HasSuffix(rules["trip_space"].Match, " "))
	expect("trailing_space_twin", "the twin has the rule text without its trailing space",
		strings.Contains(text(twin), "trip m") && !matches(twin, "trip_space"))

	fits, misfit := at("category_fits"), at("category_misfit")
	expect("category_fits", "category-only edit fits the matched rule's spending result",
		matches(fits, "ovl_any") && editCategory(fits) != "" && !hasKind(fits) && d.SpendingCategories[editCategory(fits)])
	expect("category_misfit", "category-only edit does not fit the matched rule's spending result",
		matches(misfit, "ovl_any") && editCategory(misfit) != "" && !hasKind(misfit) && !d.SpendingCategories[editCategory(misfit)])

	kind := at("kind_override")
	expect("kind_override", "kind edit on a row the rule text matches", matches(kind, "ovl_any") && hasKind(kind))

	inv := at("invest_marker")
	expect("invest_marker", "investment_move rule matches a bank debit with the liquidity marker",
		matches(inv, "inv_fund") && rules["inv_fund"].Class == classInvestmentMove && inv.Input.Row.Type == txTypeDebit &&
			strings.Contains(text(inv), cashflowFold(cashflowOracleMarker)))

	bill := at("card_payment_bank")
	expect("card_payment_bank", "card-payment rule matches a bank debit",
		matches(bill, "bill_pay") && rules["bill_pay"].Class == classCardPayment && bill.Input.AccountType == accountTypeBank)

	for _, id := range []string{"identity_salary", "identity_rsu", "identity_other_income", "identity_provider_w", "identity_own_account"} {
		c := at(id)
		expect(id, "identity source with text the open rule matches", matches(c, "ovl_any") && c.Input.Row.SourceClass != "" && rules["ovl_any"].Direction == "")
	}

	future := at("committed_future")
	expect("committed_future", "pending row dated after today, with text a rule matches",
		matches(future, "ovl_any") && future.Input.Row.Status == txStatusPending && future.Input.Row.Date > cashflowOracleToday.Format(cashflowDayLayout))

	offset := at("month_offset")
	expect("month_offset", "month offset is the only edit", matches(offset, "ovl_any") && offset.Input.Override != nil &&
		offset.Input.Override.MonthOffset != nil && editCategory(offset) == "" && !hasKind(offset))

	reviewed := at("reviewed_only")
	expect("reviewed_only", "reviewed mark is the only edit",
		matches(reviewed, "ovl_any") && reviewed.Input.Override != nil && reviewed.Input.Override.Reviewed != nil &&
			*reviewed.Input.Override.Reviewed && editCategory(reviewed) == "" && !hasKind(reviewed))

	card := at("card_rule")
	expect("card_rule", "bank-scope card row whose text the card rule matches", card.Input.AccountType == accountTypeCredit && matches(card, "card_shop"))

	payment := at("edit_bill_groceries")
	expect("edit_bill_groceries", "category-only edit on a card-payment text, the category fits spending only",
		matches(payment, "bill_pay") && editCategory(payment) == "Groceries" && !hasKind(payment) &&
			d.SpendingCategories["Groceries"] && rules["bill_pay"].Class == classCardPayment)

	catOnly := at("ovl_cat_only")
	expect("ovl_cat_only", "category-only edit that fits spending, unreviewed",
		matches(catOnly, "ovl_any") && editCategory(catOnly) == "Groceries" && !hasKind(catOnly) &&
			d.SpendingCategories["Groceries"] && catOnly.Input.Override.Reviewed == nil)

	kindCat := at("ovl_kind_cat")
	expect("ovl_kind_cat", "kind and category edit, unreviewed",
		matches(kindCat, "ovl_any") && editCategory(kindCat) == "Groceries" && hasKind(kindCat) && kindCat.Input.Override.Reviewed == nil)

	kindOnly := at("ovl_kind_only")
	expect("ovl_kind_only", "kind-only edit, unreviewed",
		matches(kindOnly, "ovl_any") && editCategory(kindOnly) == "" && hasKind(kindOnly) && kindOnly.Input.Override.Reviewed == nil)

	vanished := at("vanished_edit")
	expect("vanished_edit", "category edit naming a category the seed does not have, on a rule-matched row",
		matches(vanished, "ovl_any") && editCategory(vanished) != "" && !d.SeedCategories[editCategory(vanished)])

	scopeCredit := at("scope_credit_debit_rule")
	expect("scope_credit_debit_rule", "bank credit with no source, whose text a debit-only rule matches",
		matches(scopeCredit, "trip_space") && scopeCredit.Input.Row.Type == txTypeCredit && scopeCredit.Input.Row.SourceClass == "" &&
			rules["trip_space"].Direction == config.RuleDirectionDebit)

	scopeCard := at("scope_card_bank_text")
	expect("scope_card_bank_text", "card row whose text a bank rule matches", scopeCard.Input.AccountType == accountTypeCredit &&
		matches(scopeCard, "ovl_any") && rules["ovl_any"].AccountType == config.RuleAccountBank)

	scopeRefund := at("scope_credit_only_rule")
	expect("scope_credit_only_rule", "bank credit that a credit-only rule matches",
		matches(scopeRefund, "credit_refund") && scopeRefund.Input.Row.Type == txTypeCredit && rules["credit_refund"].Direction == config.RuleDirectionCredit)

	elsewhere := at("own_elsewhere")
	expect("own_elsewhere", "own-elsewhere source with text the rule matches", elsewhere.Input.Row.SourceClass == sourceOwnElsewhere && matches(elsewhere, "ovl_any"))

	ownFlag := at("own_flag")
	expect("own_flag", "own-transfer flag with text the rule matches", ownFlag.Input.Row.OwnTransfer && ownFlag.Input.Row.SourceClass == "" && matches(ownFlag, "ovl_any"))

	person := at("own_same_person")
	expect("own_same_person", "same-person class with text the rule matches",
		d.Classes[person.Input.Row.PluggyCategoryID].Class == classSamePersonTransfer && person.Input.Row.SourceClass == "" && matches(person, "ovl_any"))

	cashOpen, cashReviewed := at("cash_open"), at("cash_reviewed")
	expect("cash_open", "cash rule matches an unreviewed row with no edit",
		matches(cashOpen, "cash_move") && cashOpen.Input.Override == nil && rules["cash_move"].Class == classCashTransfer)
	expect("cash_reviewed", "cash rule matches and the row carries the reviewed mark",
		matches(cashReviewed, "cash_move") && cashReviewed.Input.Override != nil && cashReviewed.Input.Override.Reviewed != nil && *cashReviewed.Input.Override.Reviewed)

	accent := at("accent_match")
	expect("accent_match", "rule text has mixed case and accents that the folded description matches",
		matches(accent, "acc_lucia") && rules["acc_lucia"].Match != cashflowFold(rules["acc_lucia"].Match))
	expect("vanished_edit", "the vanished category is not in the seed", !d.SeedCategories["Retired Tag"])
}

// TestCashflowBaselineSituationsOccur fails if the fixture stops covering a required case.
func TestCashflowBaselineSituationsOccur(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineSetRules(t, svc, cashflowBaselineRules())
	d, rows := cashflowBaselineClassify(t, svc)
	cashflowBaselineCheckSituations(t, d, rows)
}

// cashflowBaselineExceptions are the rows whose result changed on purpose: a manual edit (a kind, or
// a category that exists) takes no rule, and the review probe ignores rules. The file keeps the
// earlier result; the test asserts the new one for these ids only.
var cashflowBaselineExceptions = map[string]cashflowBaselineLine{
	"category_fits": {ID: "category_fits", Bucket: "spending", Category: "Groceries", EffectiveMonth: "2026-11",
		EffectiveDate: "2026-11-10", Cents: -1200},
	"category_misfit": {ID: "category_misfit", Bucket: "spending", Category: "Eating Out", ReviewReason: "",
		InReview: true, QueueReason: reasonUncategorized, EffectiveMonth: "2026-11", EffectiveDate: "2026-11-11", Cents: -1300},
	"edit_bill_groceries": {ID: "edit_bill_groceries", Bucket: "spending", Category: "Groceries",
		EffectiveMonth: "2026-11", EffectiveDate: "2026-11-20", Cents: -800},
	"ovl_cat_only": {ID: "ovl_cat_only", Bucket: "spending", Category: "Groceries", ReviewReason: reasonBankTransfers,
		InReview: true, QueueReason: reasonBankTransfers, EffectiveMonth: "2026-11", EffectiveDate: "2026-11-21", Cents: -900},
	"ovl_kind_cat": {ID: "ovl_kind_cat", Bucket: "spending", Category: "Groceries",
		InReview: true, QueueReason: reasonBankTransfers, EffectiveMonth: "2026-11", EffectiveDate: "2026-11-22", Cents: -950},
	"ovl_kind_only": {ID: "ovl_kind_only", Bucket: "spending", Category: categoryUncategorized,
		InReview: true, QueueReason: reasonBankTransfers, EffectiveMonth: "2026-11", EffectiveDate: "2026-11-23", Cents: -970},
}

// TestCashflowBaselineMatchesFile compares every row's full result with testdata/cashflow_baseline.json.
// The file is never re-recorded: a changed result needs an explicit exception in the test.
func TestCashflowBaselineMatchesFile(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineSetRules(t, svc, cashflowBaselineRules())
	d, rows := cashflowBaselineClassify(t, svc)
	want := readCashflowBaseline(t)
	for i := range want {
		if exc, ok := cashflowBaselineExceptions[want[i].ID]; ok {
			want[i] = exc
		}
	}
	cashflowBaselineCompare(t, cashflowBaselineLines(rows, d.SeedCategories), want)
}

func cashflowBaselineKind(kind string) *string { return &kind }

func cashflowBaselineInt(v int) *int { return &v }
