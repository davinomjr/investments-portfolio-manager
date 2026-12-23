package db

import (
	"database/sql"
	"sort"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

type ruleAccount struct {
	name      string
	account   config.RuleAccountType
	direction config.RuleDirection
}

var ruleAccounts = []ruleAccount{
	{"bank", config.RuleAccountBank, ""},
	{"credit debit", config.RuleAccountCredit, config.RuleDirectionDebit},
	{"credit credit", config.RuleAccountCredit, config.RuleDirectionCredit},
	{"credit none", config.RuleAccountCredit, ""},
}

// wantAllowed is the allowed-effects table: the resolved class is the one the rule would apply.
func wantAllowed(acct ruleAccount, class string) bool {
	if acct.account == config.RuleAccountBank {
		return true
	}
	if acct.direction == config.RuleDirectionCredit {
		return class == cashflowKindSpending || class == cashflowClassCardPayment || class == cashflowClassCashTransfer
	}
	return class == cashflowKindSpending
}

func ruleFor(acct ruleAccount, class, category string) config.CashflowRule {
	return config.CashflowRule{
		ID:          "r",
		Match:       "merchant text",
		AccountType: acct.account,
		Direction:   acct.direction,
		Class:       class,
		Category:    category,
	}
}

// seedCategoryOfKind returns a category name from the migrated seed.
func seedCategoryOfKind(t *testing.T, database *sql.DB, kind string) string {
	t.Helper()
	var name string
	if err := database.QueryRow(`SELECT name FROM cashflow_categories WHERE kind = ? ORDER BY name LIMIT 1`, kind).Scan(&name); err != nil {
		t.Fatalf("seed category of kind %q: %v", kind, err)
	}
	return name
}

func sortedClasses() []string {
	out := make([]string, 0, len(cashflowClasses))
	for c := range cashflowClasses {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func TestResolveCashflowRulesClassOnly(t *testing.T) {
	database := openMigrated(t)
	for _, class := range sortedClasses() {
		for _, acct := range ruleAccounts {
			name := class + " " + acct.name
			_, err := ResolveCashflowRules(database, []config.CashflowRule{ruleFor(acct, class, "")})
			if got, want := err == nil, wantAllowed(acct, class); got != want {
				t.Errorf("%s: allowed=%v, want %v (err=%v)", name, got, want, err)
			}
		}
	}
}

func TestResolveCashflowRulesCategoryOnlyTakesKindClass(t *testing.T) {
	database := openMigrated(t)
	for _, kind := range []string{cashflowKindSpending, cashflowKindIncome} {
		category := seedCategoryOfKind(t, database, kind)
		for _, acct := range ruleAccounts {
			name := kind + " category " + acct.name
			resolved, err := ResolveCashflowRules(database, []config.CashflowRule{ruleFor(acct, "", category)})
			if got, want := err == nil, wantAllowed(acct, kind); got != want {
				t.Errorf("%s: allowed=%v, want %v (err=%v)", name, got, want, err)
			}
			if err == nil && resolved[0].Class != kind {
				t.Errorf("%s: resolved class %q, want %q", name, resolved[0].Class, kind)
			}
		}
	}
}

func TestResolveCashflowRulesClassWithCategoryFit(t *testing.T) {
	database := openMigrated(t)
	spendCat := seedCategoryOfKind(t, database, cashflowKindSpending)
	incomeCat := seedCategoryOfKind(t, database, cashflowKindIncome)
	for _, class := range sortedClasses() {
		for _, cat := range []struct{ name, kind string }{{spendCat, cashflowKindSpending}, {incomeCat, cashflowKindIncome}} {
			for _, acct := range ruleAccounts {
				fits := class == cat.kind
				want := fits && wantAllowed(acct, class)
				_, err := ResolveCashflowRules(database, []config.CashflowRule{ruleFor(acct, class, cat.name)})
				if got := err == nil; got != want {
					t.Errorf("class %s with %s category, %s: allowed=%v, want %v", class, cat.kind, acct.name, got, want)
				}
			}
		}
	}
}

func TestResolveCashflowRulesUnknownClassAndCategory(t *testing.T) {
	database := openMigrated(t)
	spendCat := seedCategoryOfKind(t, database, cashflowKindSpending)
	cases := []struct {
		name string
		rule config.CashflowRule
	}{
		{"unknown class", ruleFor(ruleAccounts[0], "not_a_class", "")},
		{"unknown class credit", ruleFor(ruleAccounts[2], "not_a_class", "")},
		{"unknown category", ruleFor(ruleAccounts[0], "", "not a category")},
		{"unknown category credit", ruleFor(ruleAccounts[1], "", "not a category")},
		{"unknown category with class", ruleFor(ruleAccounts[0], cashflowKindSpending, "not a category")},
		{"known category wrong case", ruleFor(ruleAccounts[0], "", wrongCase(t, spendCat))},
	}
	for _, c := range cases {
		if _, err := ResolveCashflowRules(database, []config.CashflowRule{c.rule}); err == nil {
			t.Errorf("%s: want error", c.name)
		}
	}
}

func TestResolveCashflowRulesErrorsNameIndexOnly(t *testing.T) {
	database := openMigrated(t)
	spendCat := seedCategoryOfKind(t, database, cashflowKindSpending)
	incomeCat := seedCategoryOfKind(t, database, cashflowKindIncome)
	const needle = "needlezq"
	var failing []config.CashflowRule
	for _, class := range append(sortedClasses(), needle+"class") {
		for _, cat := range []string{"", spendCat, incomeCat, needle + "cat"} {
			for _, acct := range ruleAccounts {
				r := ruleFor(acct, class, cat)
				r.ID = needle + "id"
				r.Match = needle + " match text"
				if _, err := ResolveCashflowRules(database, []config.CashflowRule{r}); err != nil {
					failing = append(failing, r)
				}
			}
		}
	}
	if len(failing) == 0 {
		t.Fatal("no failing cases generated")
	}
	banned := append([]string{needle, spendCat, incomeCat, "spending", "income", "card_payment", "cash_transfer"}, sortedClasses()...)
	for _, r := range failing {
		_, err := ResolveCashflowRules(database, []config.CashflowRule{ruleFor(ruleAccounts[0], "", ""), r})
		if err == nil {
			t.Fatalf("rule %+v: want error", r)
		}
		msg := err.Error()
		if !strings.HasPrefix(msg, "CASHFLOW_RULES rule 2: ") {
			t.Errorf("error %q does not name CASHFLOW_RULES rule 2", msg)
		}
		for _, b := range banned {
			if b != "" && strings.Contains(msg, b) {
				t.Errorf("error %q contains %q", msg, b)
			}
		}
	}
}

func TestResolveCashflowRulesEmptyAndNoRules(t *testing.T) {
	database := openMigrated(t)
	got, err := ResolveCashflowRules(database, nil)
	if err != nil || got != nil {
		t.Fatalf("nil rules: got %v, %v", got, err)
	}
}

func TestResolveCashflowRulesRejectsBadRuleOnMigratedDB(t *testing.T) {
	database := openMigrated(t)
	valid := ruleFor(ruleAccounts[0], cashflowClassCardPayment, "")
	bad := ruleFor(ruleAccounts[1], cashflowClassCardPayment, "")
	if _, err := ResolveCashflowRules(database, []config.CashflowRule{valid, bad}); err == nil {
		t.Fatal("bad rule on migrated database: want error")
	} else if err.Error() != "CASHFLOW_RULES rule 2: effect not allowed for account" {
		t.Fatalf("error = %q", err)
	}
}

// wrongCase returns the name with its letter case changed, and fails the test if it could not.
func wrongCase(t *testing.T, name string) string {
	t.Helper()
	if up := strings.ToUpper(name); up != name {
		return up
	}
	if low := strings.ToLower(name); low != name {
		return low
	}
	t.Fatalf("seed category %q has no letter case to change", name)
	return ""
}
