package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Needles and categories are made up.
const (
	factsNeedle       = "merchant m"
	factsNewerNeedle  = "merchant m e"
	factsCategory     = "Groceries"
	factsVanished     = "Vanished Category"
	factsToday        = "2026-05-20"
	factsFutureDate   = "2026-06-01"
	factsPastDate     = "2026-05-10"
	factsInvalidMatch = "invalid text here"
)

// factsRule is a bank spending rule that takes the row into factsCategory.
func factsRule(id, match string) db.ResolvedCashflowRule {
	return ruleTestRule(id, match, accountTypeBank, "", classSpending, factsCategory)
}

// factsRules are newest first, as the loader gives them: the newer rule takes a narrower text.
func factsRules() []db.ResolvedCashflowRule {
	return []db.ResolvedCashflowRule{factsRule("r_newer", factsNewerNeedle), factsRule("r_old", factsNeedle)}
}

// factsRow is a posted bank debit with the given description and the generic seed class.
func factsRow(desc string) cashflowRow {
	row := ruleTestRow(desc, txTypeDebit, "", ruleTestCatSeedGeneric)
	row.Date = factsPastDate
	return row
}

// factsData builds classifier data by hand. Every input carries the rules, as the loader gives them.
func factsData(rules []db.ResolvedCashflowRule, inputs ...cashflowInput) cashflowData {
	seed := map[string]bool{factsCategory: true, "Salary": true}
	d := cashflowData{
		Today:              factsToday,
		Classes:            ruleTestClasses(),
		SeedCategories:     seed,
		SpendingCategories: map[string]bool{factsCategory: true},
		IncomeCategories:   map[string]bool{"Salary": true},
		Rules:              rules,
	}
	for _, in := range inputs {
		in.Rules = rules
		in.Today = factsToday
		in.Classes = ruleTestClasses()
		d.Inputs = append(d.Inputs, in)
	}
	return d
}

// factsFor returns the facts of the rule with id, failing when the rule is not valid.
func factsFor(t *testing.T, d cashflowData, id string) models.CashflowRuleFacts {
	t.Helper()
	f, ok := cashflowRuleFactsByID(d, d.classifyAll())[id]
	if !ok {
		t.Fatalf("rule %s has no facts", id)
	}
	return f
}

func kindPtr(kind string) *string { return &kind }

func TestCashflowRuleFactsCases(t *testing.T) {
	tests := []struct {
		name   string
		rules  []db.ResolvedCashflowRule
		inputs []cashflowInput
		id     string
		want   models.CashflowRuleFacts
	}{
		{
			name:   "fits none",
			rules:  []db.ResolvedCashflowRule{factsRule("r_old", "absent text")},
			inputs: []cashflowInput{{Row: factsRow("merchant m charge"), AccountType: accountTypeBank}},
			id:     "r_old",
			want:   models.CashflowRuleFacts{},
		},
		{
			name:   "newer rule",
			rules:  factsRules(),
			inputs: []cashflowInput{{Row: factsRow("merchant m e charge"), AccountType: accountTypeBank}},
			id:     "r_old",
			want:   models.CashflowRuleFacts{Fits: 1, Newer: 1},
		},
		{
			name:   "kind edit",
			rules:  factsRules(),
			inputs: []cashflowInput{{Row: factsRow("merchant m charge"), AccountType: accountTypeBank, Override: &cashflowOverride{Kind: kindPtr(kindMove)}}},
			id:     "r_old",
			want:   models.CashflowRuleFacts{Fits: 1, Edited: 1},
		},
		{
			name:   "category edit",
			rules:  factsRules(),
			inputs: []cashflowInput{{Row: factsRow("merchant m charge"), AccountType: accountTypeBank, Override: &cashflowOverride{Category: factsCategory}}},
			id:     "r_old",
			want:   models.CashflowRuleFacts{Fits: 1, Edited: 1},
		},
		{
			name:  "protected row",
			rules: factsRules(),
			inputs: []cashflowInput{{
				Row: func() cashflowRow {
					row := ruleTestRow("merchant m pay", txTypeCredit, sourceSalary, ruleTestCatSeedSalary)
					row.Date = factsPastDate
					return row
				}(),
				AccountType: accountTypeBank,
			}},
			id:   "r_old",
			want: models.CashflowRuleFacts{Fits: 1, Protected: 1},
		},
		{
			name:  "only future rows",
			rules: factsRules(),
			inputs: []cashflowInput{
				{Row: futureRow("merchant m one"), AccountType: accountTypeBank},
				{Row: futureRow("merchant m two"), AccountType: accountTypeBank},
			},
			id:   "r_old",
			want: models.CashflowRuleFacts{Fits: 2, Future: 2},
		},
		{
			name:  "pending future salary row is protected",
			rules: factsRules(),
			inputs: []cashflowInput{{
				Row:         futureSalaryRow("merchant m pay"),
				AccountType: accountTypeBank,
			}},
			id:   "r_old",
			want: models.CashflowRuleFacts{Fits: 1, Protected: 1},
		},
		{
			name:   "future row fitting a newer rule counts as future",
			rules:  factsRules(),
			inputs: []cashflowInput{{Row: futureRow("merchant m e charge"), AccountType: accountTypeBank}},
			id:     "r_old",
			want:   models.CashflowRuleFacts{Fits: 1, Future: 1},
		},
		{
			name:  "mix whose parts add up",
			rules: factsRules(),
			inputs: []cashflowInput{
				{Row: factsRow("merchant m a"), AccountType: accountTypeBank},
				{Row: factsRow("merchant m b"), AccountType: accountTypeBank, Override: &cashflowOverride{Kind: kindPtr(kindMove)}},
				{Row: ruleTestRow("merchant m c", txTypeCredit, sourceSalary, ruleTestCatSeedSalary), AccountType: accountTypeBank},
				{Row: futureRow("merchant m d"), AccountType: accountTypeBank},
				{Row: factsRow("merchant m e charge"), AccountType: accountTypeBank},
			},
			id:   "r_old",
			want: models.CashflowRuleFacts{Fits: 5, Decided: 1, Edited: 1, Protected: 1, Future: 1, Newer: 1},
		},
		{
			name:   "edited and protected count only as edited",
			rules:  factsRules(),
			inputs: []cashflowInput{{Row: ruleTestRow("merchant m pay", txTypeCredit, sourceSalary, ruleTestCatSeedSalary), AccountType: accountTypeBank, Override: &cashflowOverride{Kind: kindPtr(kindIncome)}}},
			id:     "r_old",
			want:   models.CashflowRuleFacts{Fits: 1, Edited: 1},
		},
		{
			name:   "edited and fitting a newer rule count only as edited",
			rules:  factsRules(),
			inputs: []cashflowInput{{Row: factsRow("merchant m e charge"), AccountType: accountTypeBank, Override: &cashflowOverride{Category: factsCategory}}},
			id:     "r_old",
			want:   models.CashflowRuleFacts{Fits: 1, Edited: 1},
		},
		{
			name:   "vanished category is not an edit",
			rules:  factsRules(),
			inputs: []cashflowInput{{Row: factsRow("merchant m charge"), AccountType: accountTypeBank, Override: &cashflowOverride{Category: factsVanished}}},
			id:     "r_old",
			want:   models.CashflowRuleFacts{Fits: 1, Decided: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := factsData(tt.rules, tt.inputs...)
			if got := factsFor(t, d, tt.id); got != tt.want {
				t.Errorf("facts = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func futureRow(desc string) cashflowRow {
	row := factsRow(desc)
	row.Status = txStatusPending
	row.Date = factsFutureDate
	return row
}

// futureSalaryRow is a pending credit from salary, dated after today.
func futureSalaryRow(desc string) cashflowRow {
	row := ruleTestRow(desc, txTypeCredit, sourceSalary, ruleTestCatSeedSalary)
	row.Status = txStatusPending
	row.Date = factsFutureDate
	return row
}

// factsCardRule is a card spending rule that takes the row into factsCategory.
func factsCardRule(id, match string) db.ResolvedCashflowRule {
	return ruleTestRule(id, match, accountTypeCredit, "", classSpending, factsCategory)
}

// factsLabel names the part a row counts under for d.Rules[index], or "" when the rule does not fit the row.
// It is worked out from the row, the rule and the newer rules, in the order the facts count them.
func factsLabel(d cashflowData, row cashflowClassified, index int) string {
	in := d.effectiveInput(row.Input)
	rule := d.Rules[index]
	if !cashflowRuleFits(in, cashflowFold(in.Row.Description), rule) {
		return ""
	}
	switch {
	case row.Result.RuleID == rule.Rule.ID:
		return "decided"
	case cashflowKindOverridden(in) || cashflowCategoryExists(in):
		return "edited"
	case cashflowProtectedRow(in):
		return "protected"
	case cashflowIsCommitted(in):
		return "future"
	}
	in.Rules = d.Rules[:index]
	if _, ok := cashflowRuleMatch(in); ok {
		return "newer"
	}
	return "none"
}

// factsRowBytes is the number of fuzz bytes one fake row takes.
const factsRowBytes = 7

// factsRowFromBytes makes one fake row from b, so the fuzzer picks the description, account type, direction,
// date, source, override and seed class.
func factsRowFromBytes(b []byte, n int) cashflowInput {
	descs := []string{"merchant m a charge", "merchant m e charge", "merchant n charge", "merchant m b"}
	accounts := []string{accountTypeBank, accountTypeCredit}
	types := []string{txTypeDebit, txTypeCredit}
	sources := []string{"", sourceSalary, sourceProviderOut, sourceOwnConnected}
	seeds := []string{ruleTestCatSeedGeneric, ruleTestCatSeedSpending, ruleTestCatSeedSalary, ruleTestCatSeedCard}
	row := ruleTestRow(descs[int(b[0])%len(descs)], types[int(b[2])%len(types)], sources[int(b[4])%len(sources)], seeds[int(b[6])%len(seeds)])
	row.ID = fmt.Sprintf("fz-%d", n)
	row.Date = factsPastDate
	switch b[3] % 3 {
	case 1:
		row.Status = txStatusPending
	case 2:
		row.Status, row.Date = txStatusPending, factsFutureDate
	}
	in := ruleTestInput(accounts[int(b[1])%len(accounts)], row)
	switch b[5] % 5 {
	case 1:
		in.Override = &cashflowOverride{Kind: kindPtr(kindSpending)}
	case 2:
		in.Override = &cashflowOverride{Kind: kindPtr(kindMove)}
	case 3:
		in.Override = &cashflowOverride{Category: factsCategory}
	case 4:
		in.Override = &cashflowOverride{Category: factsVanished}
	}
	return in
}

// FuzzCashflowRuleFactsSum checks, for every valid rule and any mix of rows, that the parts add up to Fits,
// that each part equals the count of rows labelled with it, and that Decided is the rule's classifier count.
func FuzzCashflowRuleFactsSum(f *testing.F) {
	f.Add([]byte{0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{1, 1, 0, 1, 1, 1, 1, 2, 0, 2, 2, 2, 2, 3, 1, 0, 0, 3, 3, 4, 0, 1, 2, 4, 4})
	f.Add([]byte{3, 0, 1, 2, 3, 4, 2, 0, 1, 0, 3, 3, 1, 2, 0, 2, 4, 1, 1, 1, 0, 0, 0, 2, 4})
	f.Fuzz(func(t *testing.T, data []byte) {
		var inputs []cashflowInput
		for i := 0; i+factsRowBytes <= len(data) && len(inputs) < 30; i += factsRowBytes {
			inputs = append(inputs, factsRowFromBytes(data[i:i+factsRowBytes], i))
		}
		rules := append([]db.ResolvedCashflowRule{factsCardRule("r_card", factsNeedle)}, factsRules()...)
		d := factsData(rules, inputs...)
		rows := d.classifyAll()
		byID := cashflowRuleFactsByID(d, rows)
		stats := cashflowRuleStatsByID(rows)
		for i, rule := range d.Rules {
			id := rule.Rule.ID
			got, ok := byID[id]
			if !ok {
				t.Fatalf("valid rule %s has no facts", id)
			}
			if sum := got.Decided + got.Edited + got.Protected + got.Future + got.Newer; sum != got.Fits {
				t.Errorf("rule %s: parts add to %d, fits %d (%+v)", id, sum, got.Fits, got)
			}
			if got.Decided != stats[id].Count {
				t.Errorf("rule %s: decided %d, classifier count %d", id, got.Decided, stats[id].Count)
			}
			want := map[string]int{}
			for _, row := range rows {
				if label := factsLabel(d, row, i); label != "" {
					want[label]++
				}
			}
			parts := map[string]int{"decided": got.Decided, "edited": got.Edited, "protected": got.Protected, "future": got.Future, "newer": got.Newer, "none": 0}
			for label, n := range parts {
				if want[label] != n {
					t.Errorf("rule %s: %s = %d, labelled %d (%+v)", id, label, n, want[label], got)
				}
			}
			if got.Fits != want["decided"]+want["edited"]+want["protected"]+want["future"]+want["newer"]+want["none"] {
				t.Errorf("rule %s: rows labelled %v do not add to fits %d", id, want, got.Fits)
			}
		}
	})
}

// A rule the validator skips has no facts, and a valid one keeps real zeros: the JSON carries null and 0.
func TestCashflowRulesListFactsShape(t *testing.T) {
	svc := casesSeed(t, casesRows, casesRules())
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, cashflowTestStoreRuleSQL, "bad_rule", 0, factsInvalidMatch, "NOPE", "", "", ""); err != nil {
		t.Fatalf("store invalid rule: %v", err)
	}
	list, err := svc.CashflowRulesList(ctx)
	if err != nil {
		t.Fatalf("CashflowRulesList: %v", err)
	}
	var sawValid, sawInvalid bool
	for _, r := range list.Rules {
		switch r.ID {
		case "bad_rule":
			sawInvalid = true
			if r.Facts != nil || r.InvalidReason == nil {
				t.Errorf("invalid rule facts = %+v, reason %v; want no facts and a reason", r.Facts, r.InvalidReason)
			}
		default:
			sawValid = true
			if r.Facts == nil {
				t.Errorf("valid rule %s has no facts", r.ID)
				continue
			}
			f := *r.Facts
			if sum := f.Decided + f.Edited + f.Protected + f.Future + f.Newer; sum != f.Fits {
				t.Errorf("rule %s: parts add to %d, fits %d", r.ID, sum, f.Fits)
			}
		}
	}
	if !sawValid || !sawInvalid {
		t.Fatalf("list has valid %v, invalid %v rules; want both", sawValid, sawInvalid)
	}
	raw, err := json.Marshal(list.Rules)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"facts":null`) || !strings.Contains(string(raw), `"newer":0`) {
		t.Errorf("JSON lacks a null facts object or a real zero: %s", raw)
	}
}

// The facts path logs nothing, and no rule text reaches a log.
func TestCashflowRuleFactsKeepsMatchOutOfLogs(t *testing.T) {
	var logs bytes.Buffer
	prevSlog, prevLog := slog.Default(), log.Writer()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	log.SetOutput(&logs)
	t.Cleanup(func() {
		slog.SetDefault(prevSlog)
		log.SetOutput(prevLog)
	})
	svc := casesSeed(t, casesRows, casesRules())
	if _, err := svc.CashflowRulesList(context.Background()); err != nil {
		t.Fatalf("CashflowRulesList: %v", err)
	}
	for _, needle := range []string{casesRuleBill, casesRuleMerchant} {
		if strings.Contains(logs.String(), needle) {
			t.Errorf("log contains match text %q: %s", needle, logs.String())
		}
	}
}

// A create and an edit return the facts of the rule they saved; they must match what the list reports.
func TestCashflowRuleWriteReturnsFactsOfFittingRule(t *testing.T) {
	ctx := context.Background()
	svc, spendName := cashflowWriteSetup(t)
	match := testfixture.Description("spend")
	created, err := svc.CreateCashflowRule(ctx, cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName},
	})))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Rule.Facts == nil || created.Rule.Facts.Fits < 1 {
		t.Fatalf("created facts = %+v, want fits of at least 1", created.Rule.Facts)
	}
	if want := factsListed(t, svc, created.Rule.ID); *created.Rule.Facts != want {
		t.Fatalf("created facts = %+v, list has %+v", *created.Rule.Facts, want)
	}

	edit := cashflowRuleEditBody(t, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": cashflowRuleEditSecondCat,
		"revision": created.Rule.Revision,
	})
	updated, err := svc.UpdateCashflowRule(ctx, created.Rule.ID, edit)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Rule.Facts == nil || updated.Rule.Facts.Fits < 1 {
		t.Fatalf("updated facts = %+v, want fits of at least 1", updated.Rule.Facts)
	}
	if want := factsListed(t, svc, updated.Rule.ID); *updated.Rule.Facts != want {
		t.Fatalf("updated facts = %+v, list has %+v", *updated.Rule.Facts, want)
	}
}

// factsListed is the facts the rules list reports for the valid rule with id.
func factsListed(t *testing.T, svc *Service, id string) models.CashflowRuleFacts {
	t.Helper()
	list, err := svc.CashflowRulesList(context.Background())
	if err != nil {
		t.Fatalf("CashflowRulesList: %v", err)
	}
	for _, r := range list.Rules {
		if r.ID == id && r.Facts != nil {
			return *r.Facts
		}
	}
	t.Fatalf("rule %s has no facts in the list", id)
	return models.CashflowRuleFacts{}
}

// spendingRow is a posted bank debit with the seed spending class, so the app alone gives it the mapped category.
func spendingRow(desc string) cashflowInput {
	row := ruleTestRow(desc, txTypeDebit, "", ruleTestCatSeedSpending)
	row.Date = factsPastDate
	return cashflowInput{Row: row, AccountType: accountTypeBank}
}

// notNeededData is factsData with one more spending category, so a rule can change a row's category.
func notNeededData(rules []db.ResolvedCashflowRule, inputs ...cashflowInput) cashflowData {
	d := factsData(rules, inputs...)
	d.SpendingCategories["Subscriptions"] = true
	return d
}

// TestCashflowRuleNotNeeded checks the not-needed flag: a decided row, and no decided or committed row that
// changes when only this rule is removed.
func TestCashflowRuleNotNeeded(t *testing.T) {
	spendingRule := func(id, match string) db.ResolvedCashflowRule {
		return ruleTestRule(id, match, accountTypeBank, "", classSpending, factsCategory)
	}
	tests := []struct {
		name   string
		rules  []db.ResolvedCashflowRule
		inputs []cashflowInput
		id     string
		want   bool
	}{
		{
			name:   "same as the app alone",
			rules:  []db.ResolvedCashflowRule{spendingRule("r_only", "merchant m")},
			inputs: []cashflowInput{spendingRow("merchant m charge")},
			id:     "r_only",
			want:   true,
		},
		{
			name: "same as the app alone but beating an older rule that differs",
			rules: []db.ResolvedCashflowRule{
				spendingRule("r_new", "merchant m e"),
				ruleTestRule("r_old", "merchant m", accountTypeBank, "", classSpending, "Subscriptions"),
			},
			inputs: []cashflowInput{spendingRow("merchant m e charge")},
			id:     "r_new",
			want:   false,
		},
		{
			name:   "posted rows unchanged but a future row that would change",
			rules:  []db.ResolvedCashflowRule{spendingRule("r_only", "merchant m")},
			inputs: []cashflowInput{spendingRow("merchant m charge"), {Row: futureRow("merchant m later"), AccountType: accountTypeBank}},
			id:     "r_only",
			want:   false,
		},
		{
			name:  "posted rows unchanged and a future row that stays the same",
			rules: []db.ResolvedCashflowRule{spendingRule("r_only", "merchant m")},
			inputs: []cashflowInput{
				spendingRow("merchant m charge"),
				func() cashflowInput {
					in := spendingRow("merchant m later")
					in.Row.Status, in.Row.Date = txStatusPending, factsFutureDate
					return in
				}(),
			},
			id:   "r_only",
			want: true,
		},
		{
			name:   "decides no row",
			rules:  []db.ResolvedCashflowRule{spendingRule("r_only", "absent text")},
			inputs: []cashflowInput{spendingRow("merchant m charge")},
			id:     "r_only",
			want:   false,
		},
		{
			name:   "newer identical rule decides and is not needed",
			rules:  []db.ResolvedCashflowRule{spendingRule("r_new", "merchant m"), spendingRule("r_old", "merchant m")},
			inputs: []cashflowInput{spendingRow("merchant m charge")},
			id:     "r_new",
			want:   true,
		},
		{
			name:   "older identical rule decides nothing while the newer one stays",
			rules:  []db.ResolvedCashflowRule{spendingRule("r_new", "merchant m"), spendingRule("r_old", "merchant m")},
			inputs: []cashflowInput{spendingRow("merchant m charge")},
			id:     "r_old",
			want:   false,
		},
		{
			name:   "older identical rule is not needed once the newer one is deleted",
			rules:  []db.ResolvedCashflowRule{spendingRule("r_old", "merchant m")},
			inputs: []cashflowInput{spendingRow("merchant m charge")},
			id:     "r_old",
			want:   true,
		},
		{
			name:  "move type rule the app alone gives the same way",
			rules: []db.ResolvedCashflowRule{ruleTestRule("r_move", "merchant m", accountTypeBank, "", classCardPayment, "")},
			inputs: []cashflowInput{{
				Row:         ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedCard),
				AccountType: accountTypeBank,
			}},
			id:   "r_move",
			want: true,
		},
		{
			name:  "move type rule that changes the row",
			rules: []db.ResolvedCashflowRule{ruleTestRule("r_move", "merchant m", accountTypeBank, "", classCardPayment, "")},
			inputs: []cashflowInput{{
				Row:         ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric),
				AccountType: accountTypeBank,
			}},
			id:   "r_move",
			want: false,
		},
		{
			name:  "card rule the app alone gives the same way",
			rules: []db.ResolvedCashflowRule{ruleTestRule("r_card", "merchant m", accountTypeCredit, "", classSpending, factsCategory)},
			inputs: []cashflowInput{{
				Row:         ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedSpending),
				AccountType: accountTypeCredit,
			}},
			id:   "r_card",
			want: true,
		},
		{
			name:  "own transfer rule over a card payment row changes only the sub",
			rules: []db.ResolvedCashflowRule{ruleTestRule("r_own", "merchant m", accountTypeBank, "", classSamePersonTransfer, "")},
			inputs: []cashflowInput{{
				Row:         ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedCard),
				AccountType: accountTypeBank,
			}},
			id:   "r_own",
			want: false,
		},
		{
			name:  "spending rule without category over a generic transfer row changes only the review reason",
			rules: []db.ResolvedCashflowRule{ruleTestRule("r_spend", "merchant m", accountTypeBank, "", classSpending, "")},
			inputs: []cashflowInput{{
				Row:         ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric),
				AccountType: accountTypeBank,
			}},
			id:   "r_spend",
			want: false,
		},
		{
			name:   "kind edit keeps the row, so nothing is decided",
			rules:  []db.ResolvedCashflowRule{spendingRule("r_only", "merchant m")},
			inputs: []cashflowInput{{Row: spendingRow("merchant m charge").Row, AccountType: accountTypeBank, Override: &cashflowOverride{Kind: kindPtr(kindMove)}}},
			id:     "r_only",
			want:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := notNeededData(tt.rules, tt.inputs...)
			if got := factsFor(t, d, tt.id).NotNeeded; got != tt.want {
				t.Errorf("not needed = %v, want %v (facts %+v)", got, tt.want, factsFor(t, d, tt.id))
			}
		})
	}
}

// FuzzCashflowRuleNotNeeded checks the property behind the flag: for every rule flagged not needed, removing it
// changes no row's bucket, sub, category or review reason, committed rows counted as posted.
func FuzzCashflowRuleNotNeeded(f *testing.F) {
	f.Add([]byte{0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{1, 1, 0, 1, 1, 1, 1, 2, 0, 2, 2, 2, 2, 3, 1, 0, 0, 3, 3, 4, 0, 1, 2, 4, 4})
	f.Add([]byte{3, 0, 1, 2, 3, 4, 2, 0, 1, 0, 3, 3, 1, 2, 0, 2, 4, 1, 1, 1, 0, 0, 0, 2, 4})
	f.Add([]byte{0, 1, 2, 0, 0, 0, 1, 1, 0, 2, 0, 0, 2, 2, 2, 2, 2, 2, 3, 0, 0, 0, 0, 0, 0})
	// A posted bank debit with the spending seed: r_g decides it and removing r_g changes nothing, so r_g is flagged.
	f.Add([]byte{2, 0, 0, 0, 0, 0, 1})
	f.Fuzz(func(t *testing.T, data []byte) {
		rules := []db.ResolvedCashflowRule{
			ruleTestRule("r_e", "merchant m e", accountTypeBank, "", classSpending, factsCategory),
			ruleTestRule("r_m", "merchant m", accountTypeBank, "", classSpending, "Subscriptions"),
			ruleTestRule("r_c", "merchant n", accountTypeCredit, "", classSpending, factsCategory),
			ruleTestRule("r_s", "merchant m", accountTypeBank, "", classSamePersonTransfer, ""),
			ruleTestRule("r_mv", "merchant m", accountTypeBank, "", classCardPayment, ""),
			ruleTestRule("r_g", "merchant", accountTypeBank, "", classSpending, factsCategory),
		}
		var inputs []cashflowInput
		for i := 0; i+factsRowBytes <= len(data) && len(inputs) < 30; i += factsRowBytes {
			inputs = append(inputs, factsRowFromBytes(data[i:i+factsRowBytes], i))
		}
		d := notNeededData(rules, inputs...)
		byID := cashflowRuleFactsByID(d, d.classifyAll())
		for i, rule := range d.Rules {
			if !byID[rule.Rule.ID].NotNeeded {
				continue
			}
			without := append(append([]db.ResolvedCashflowRule{}, d.Rules[:i]...), d.Rules[i+1:]...)
			for _, in := range d.Inputs {
				eff := d.effectiveInput(in)
				eff.Today = ""
				before := eff
				before.Rules = d.Rules
				after := eff
				after.Rules = without
				b, a := classifyCashflow(before), classifyCashflow(after)
				if b.Bucket != a.Bucket || b.Sub != a.Sub || b.Category != a.Category || b.ReviewReason != a.ReviewReason {
					t.Fatalf("rule %s is flagged not needed but removing it changes row %q: %+v -> %+v",
						rule.Rule.ID, in.Row.Description, b, a)
				}
			}
		}
	})
}
