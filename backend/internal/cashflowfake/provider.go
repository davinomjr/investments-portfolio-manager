package cashflowfake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Provider account scenarios. Every name, marker and amount is made up; the
// provider item has no real connector behind it.
const (
	// ScenarioProviderOff is the baseline: the provider variables are absent.
	ScenarioProviderOff Scenario = "provider-off"
	// ScenarioProviderNotReady lists the item and configures it, but the gate has not opened.
	ScenarioProviderNotReady Scenario = "provider-not-ready"
	// ScenarioProviderReady is active: dollar rows convert with stored rates.
	ScenarioProviderReady Scenario = "provider-ready"
	// ScenarioProviderMissingRate is active, and its dollar rows have no stored rate.
	ScenarioProviderMissingRate Scenario = "provider-missing-rate"
	// ScenarioProviderWarned is active, with a manual income edit on a provider credit that counts twice.
	ScenarioProviderWarned Scenario = "provider-warned"
)

const (
	envProviderItem     = "CASHFLOW_PROVIDER_ITEM_ID"
	envProviderRSU      = "CASHFLOW_PROVIDER_RSU_MARKERS"
	envProviderBroker   = "CASHFLOW_PROVIDER_BROKER_MARKERS"
	envPluggyItems      = "PLUGGY_ITEM_IDS"
	errProviderSeed     = "cashflowfake: seed provider account"
	fakeItemProvider    = "fake-item-provider"
	fakeProviderName    = "Fake Provider"
	fakeAccProviderUSD  = "fake-acc-provider-usd"
	fakeAccProviderBRL  = "fake-acc-provider-brl"
	fakeProviderRSU     = "fake rsu vest"
	fakeProviderBroker  = "fake broker move"
	fakeProviderRSUText = "Fake RSU Vest"
	fakeBrokerText      = "Fake Broker Move"
	fakeProviderIn      = "Fake Transfer In"
	fakeDollarCurrency  = "USD"
	fakeRateBuy         = "5.00"
	// Rates cover this many days before today, so the rows of the scenario have one.
	fakeRateDays = 30
	// Source class the classifier gives a provider credit that is an RSU payment.
	sourceRSUClass = "rsu"
	kindIncomeEdit = "income"
	// Items listed for the API: the base fake items and the provider item.
	providerLinked = fakeItemBank + "," + fakeItemCard + "," + fakeItemProvider
)

// providerScenario reports whether s seeds or configures the provider account.
func providerScenario(s Scenario) bool {
	switch s {
	case ScenarioProviderNotReady, ScenarioProviderReady, ScenarioProviderMissingRate, ScenarioProviderWarned, ScenarioInvestments, ScenarioHistory:
		return true
	}
	return false
}

// ProviderEnv returns the settings a provider scenario needs beyond the base environment, or nil.
func ProviderEnv(s Scenario) []EnvVar {
	if !providerScenario(s) {
		return nil
	}
	return []EnvVar{
		{Name: envPluggyItems, Value: providerLinked},
		{Name: envProviderItem, Value: fakeItemProvider},
		{Name: envProviderRSU, Value: fakeProviderRSU},
		{Name: envProviderBroker, Value: fakeProviderBroker},
	}
}

// EnvFor returns the environment of a built database for scenario s: the base settings, with the scenario's own
// settings replacing any base setting of the same name.
func EnvFor(r Result, s Scenario, noReserve, noLiquidity bool) []EnvVar {
	extra := append(ScenarioEnv(s), ProviderEnv(s)...)
	replaced := make(map[string]bool, len(extra))
	for _, e := range extra {
		replaced[e.Name] = true
	}
	var out []EnvVar
	for _, e := range r.EnvOmitting(noReserve, noLiquidity) {
		if !replaced[e.Name] {
			out = append(out, e)
		}
	}
	return append(out, extra...)
}

// addProvider seeds the provider item, its dollar account, a provider bank account and the rows the scenario
// needs. The activation row and the rates are written directly; the scenario reads state, it never runs the gate.
func addProvider(ctx context.Context, database *sql.DB, s Scenario, now time.Time) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New(errProviderSeed)
		}
	}()
	stamp := now.UTC().Format(stampFormatRFC)
	today := now.In(brt)
	exec := func(q string, args ...any) error {
		if _, err := database.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("%s: %w", errProviderSeed, err)
		}
		return nil
	}
	if err := exec(`INSERT INTO pluggy_items(item_id, connector_name, status, health_error, checked_at, last_updated_at, transactions_updated) VALUES(?, ?, 'UPDATED', '', ?, ?, 1)`,
		fakeItemProvider, fakeProviderName, stamp, stamp); err != nil {
		return err
	}
	accountSQL := `INSERT INTO accounts(id, item_id, type, subtype, name, currency, synced_at, history_complete_at, history_first_complete_at, last_complete_fetch_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	for _, a := range []struct{ id, name, currency string }{
		{fakeAccProviderUSD, "Fake Dollar Account", fakeDollarCurrency},
		{fakeAccProviderBRL, "Fake Provider Bank", fakeCurrency},
	} {
		if err := exec(accountSQL, a.id, fakeItemProvider, accountType, subtypeChk, a.name, a.currency, stamp, stamp, stamp, stamp); err != nil {
			return err
		}
	}

	var readyAt any
	if s != ScenarioProviderNotReady {
		readyAt = stamp
	}
	if err := exec(`INSERT INTO cashflow_provider_activation(id, item_id, activated_at, ready_at) VALUES(1, ?, ?, ?)`,
		fakeItemProvider, stamp, readyAt); err != nil {
		return err
	}
	if s != ScenarioProviderMissingRate {
		if err := storeProviderRates(ctx, database, today); err != nil {
			return err
		}
	}
	if s == ScenarioProviderNotReady {
		return nil
	}

	rsuDay := today.AddDate(0, 0, -3).Format(time.DateOnly)
	brokerDay := today.AddDate(0, 0, -2).Format(time.DateOnly)
	rows := []struct {
		row      testfixture.Row
		currency string
	}{
		{testfixture.Row{ID: "fake-tx-provider-rsu", AccountID: fakeAccProviderUSD, Date: rsuDay, Description: testfixture.Description(fakeProviderRSUText), Amount: 10, Type: creditType, Status: txStatusPosted}, fakeDollarCurrency},
		{testfixture.Row{ID: "fake-tx-provider-broker", AccountID: fakeAccProviderUSD, Date: brokerDay, Description: testfixture.Description(fakeBrokerText), Amount: -4, Type: debitType, Status: txStatusPosted}, fakeDollarCurrency},
		{testfixture.Row{ID: "fake-tx-provider-in", AccountID: fakeAccProviderBRL, Date: brokerDay, Description: testfixture.Description(fakeProviderIn), Amount: 50, Type: creditType, Status: txStatusPosted}, fakeCurrency},
	}
	for _, r := range rows {
		if err := testfixture.InsertTransaction(&buildHelper{}, database, r.row); err != nil {
			return fmt.Errorf("%s: insert row: %w", errProviderSeed, err)
		}
		if err := exec(`UPDATE transactions SET currency = ? WHERE id = ?`, r.currency, r.row.ID); err != nil {
			return err
		}
	}
	if err := exec(`UPDATE transactions SET source_class = ? WHERE id = ?`, sourceRSUClass, "fake-tx-provider-in"); err != nil {
		return err
	}
	if s == ScenarioProviderWarned {
		if err := exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind) VALUES(?, '', ?, ?)`,
			"fake-tx-provider-in", stamp, kindIncomeEdit); err != nil {
			return err
		}
	}
	return nil
}

// storeProviderRates writes one made-up buy rate per day for the window before today, and its coverage.
func storeProviderRates(ctx context.Context, database *sql.DB, today time.Time) error {
	first := today.AddDate(0, 0, -fakeRateDays)
	for d := first; !d.After(today); d = d.AddDate(0, 0, 1) {
		if _, err := database.ExecContext(ctx, `INSERT INTO fx_rates(currency, date, buy) VALUES(?, ?, ?)`,
			fakeDollarCurrency, d.Format(time.DateOnly), fakeRateBuy); err != nil {
			return fmt.Errorf("%s: insert rate: %w", errProviderSeed, err)
		}
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO fx_rate_coverage(currency, first_day, last_day) VALUES(?, ?, ?)`,
		fakeDollarCurrency, first.Format(time.DateOnly), today.Format(time.DateOnly)); err != nil {
		return fmt.Errorf("%s: insert coverage: %w", errProviderSeed, err)
	}
	return nil
}
