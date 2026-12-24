package cashflowfake

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// envCashflowRules is the variable the API reads the description rules from.
const envCashflowRules = "CASHFLOW_RULES"

// rulesJSON holds the rules of the rules scenario, one line so the printed
// NAME=value line can be exported as it is. The first three are the review
// markers and the no-match rule. The rest are newest first, one per notice
// case: duplicate_newer and duplicate_older share a match, so the newer one
// is not needed and the older one is decided by none.
const rulesJSON = `[` +
	`{"id":"subscriptions","match":"FAKE SUBSCRIPTION MARKER","account_type":"CREDIT","direction":"debit","category":"Subscriptions"},` +
	`{"id":"bill_debit","match":"FAKE BILL PAYMENT MARKER","account_type":"BANK","direction":"debit","class":"card_payment"},` +
	`{"id":"no_match","match":"FAKE UNUSED MARKER","account_type":"BANK","class":"spending"},` +
	`{"id":"duplicate_newer","match":"FAKE DUPLICATE MARKER","account_type":"BANK","direction":"debit","class":"spending"},` +
	`{"id":"duplicate_older","match":"FAKE DUPLICATE MARKER","account_type":"BANK","direction":"debit","class":"spending"},` +
	`{"id":"kind_edit","match":"FAKE KIND MARKER","account_type":"BANK","direction":"debit","class":"spending"},` +
	`{"id":"category_edit","match":"FAKE CATEGORY MARKER","account_type":"BANK","direction":"debit","class":"spending"},` +
	`{"id":"protected_own","match":"own account marker","account_type":"BANK","direction":"debit","class":"spending"},` +
	`{"id":"future_only","match":"FAKE FUTURE MARKER","account_type":"BANK","direction":"debit","class":"spending"},` +
	`{"id":"mix_newer","match":"FAKE MIX MARKER","account_type":"BANK","direction":"debit","class":"spending"},` +
	`{"id":"mix","match":"FAKE MIX MARKER","account_type":"BANK","direction":"debit","class":"generic_transfer"}` +
	`]`

const (
	// Stored with the validator's refusal in mind: the import never writes it, so it is inserted as is.
	invalidRuleSQL   = `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at) VALUES(?, 0, ?, ?, '', '', '', '', 1, ?)`
	invalidRuleID    = "invalid_account"
	invalidRuleMatch = "FAKE INVALID MARKER"
	invalidAccount   = "SAVINGS"

	kindOverrideSQL     = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind) VALUES(?, '', ?, ?)`
	categoryOverrideSQL = `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, ?, ?)`
	// A seed spending category, so the override is an existing category.
	existingCategory = "Eating Out"
)

// rulesRow is one fake transaction of the rules scenario. A kind or category
// override is set when kind or category is not empty. Pending rows are dated
// tomorrow, so the classifier keeps them committed.
type rulesRow struct {
	id, account, label, sourceClass, kind, category string
	pending                                         bool
	day                                             int
	cents                                           int64
}

// addRulesRows adds the rows that the rules in rulesJSON decide, fit or leave
// alone, and the invalid stored rule. Rows are dated in the last full month,
// except the pending ones.
func addRulesRows(ctx context.Context, database *sql.DB, now time.Time) error {
	if _, err := database.ExecContext(ctx, invalidRuleSQL, invalidRuleID, invalidRuleMatch, invalidAccount, now.UTC().Format(stampFormatRFC)); err != nil {
		return fmt.Errorf("cashflowfake: insert invalid rule: %w", err)
	}

	today := now.In(brt)
	lastFull := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, brt)
	tomorrow := time.Date(today.Year(), today.Month(), today.Day()+1, 0, 0, 0, 0, brt)
	stamp := now.UTC().Format(stampFormatRFC)

	rows := []rulesRow{
		{id: "fake-tx-rules-duplicate", account: fakeAccBank, label: "FAKE DUPLICATE MARKER", day: 4, cents: -1000},
		{id: "fake-tx-rules-kind", account: fakeAccBank, label: "FAKE KIND MARKER", kind: "spending", day: 6, cents: -2000},
		{id: "fake-tx-rules-category", account: fakeAccBank, label: "FAKE CATEGORY MARKER", category: existingCategory, day: 8, cents: -3000},
		{id: "fake-tx-rules-future", account: fakeAccBank, label: "FAKE FUTURE MARKER", pending: true, cents: -4000},
		{id: "fake-tx-rules-mix-plain", account: fakeAccBank, label: "FAKE MIX MARKER", day: 11, cents: -5000},
		{id: "fake-tx-rules-mix-kind", account: fakeAccBank, label: "FAKE MIX MARKER", kind: "spending", day: 12, cents: -6000},
		{id: "fake-tx-rules-mix-future", account: fakeAccBank, label: "FAKE MIX MARKER", pending: true, cents: -7000},
		{id: "fake-tx-rules-mix-own", account: fakeAccBank, label: "FAKE MIX MARKER", sourceClass: sourceOwnElsewhere, day: 13, cents: -8000},
	}

	h := &buildHelper{}
	for _, r := range rows {
		date := time.Date(lastFull.Year(), lastFull.Month(), r.day, 0, 0, 0, 0, brt)
		status := txStatusPosted
		if r.pending {
			date = tomorrow
			status = txStatusPending
		}
		row := testfixture.Row{
			ID:          r.id,
			AccountID:   r.account,
			Date:        date.Format(time.DateOnly),
			Description: testfixture.Description(r.label),
			Amount:      float64(r.cents) / centsPerUnit,
			Type:        debitType,
			Status:      status,
		}
		if err := testfixture.InsertTransaction(h, database, row); err != nil {
			return fmt.Errorf("cashflowfake: insert rules row: %w", err)
		}
		if r.sourceClass != "" {
			if _, err := database.ExecContext(ctx, setSourceClassSQL, r.sourceClass, r.id); err != nil {
				return fmt.Errorf("cashflowfake: set rules source class: %w", err)
			}
		}
		if r.kind != "" {
			if _, err := database.ExecContext(ctx, kindOverrideSQL, r.id, stamp, r.kind); err != nil {
				return fmt.Errorf("cashflowfake: insert rules kind override: %w", err)
			}
		}
		if r.category != "" {
			if _, err := database.ExecContext(ctx, categoryOverrideSQL, r.id, r.category, stamp); err != nil {
				return fmt.Errorf("cashflowfake: insert rules category override: %w", err)
			}
		}
	}
	return nil
}

// ScenarioEnv returns the settings the API needs for scenario s beyond the
// build's own. Only the rules scenario adds one.
func ScenarioEnv(s Scenario) []EnvVar {
	if s != ScenarioRules {
		return nil
	}
	return []EnvVar{{Name: envCashflowRules, Value: rulesJSON}}
}
