package cashflowfake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Scenario names a sync state applied to the built database.
type Scenario string

const (
	ScenarioHealthy         Scenario = "healthy"
	ScenarioFailed          Scenario = jobFailed
	ScenarioRunning         Scenario = "running"
	ScenarioStale           Scenario = "stale"
	ScenarioUnhealthy       Scenario = "unhealthy"
	ScenarioItemOnly        Scenario = "item-only"
	ScenarioPartialAccounts Scenario = "partial-accounts"
	ScenarioDueNow          Scenario = "due-now"
	ScenarioReview          Scenario = "review"
	// ScenarioRules is the review data with the description rules set in CASHFLOW_RULES.
	ScenarioRules Scenario = "rules"
	// ScenarioInvested adds Put In rows over one page and a Taken Out row to this month.
	ScenarioInvested Scenario = "invested"
	// ScenarioIncome adds salary, RSU and other income to this month and the last full month, with a negative income row and a pending row moved back into this month.
	ScenarioIncome Scenario = "income"
	// ScenarioInvestments adds positions, deposits and investment imports, with the provider account on.
	ScenarioInvestments Scenario = "investments"
	// ScenarioHistory is the investments data with past snapshots and a second removed position.
	ScenarioHistory Scenario = "history"
)

const (
	errUnknownScenario = "cashflowfake: unknown scenario"
	errNoFakeItem      = "cashflowfake: fake item row missing"
	errNoLaterDay      = "cashflowfake: no day later this month for a due-now row"
	errApplyFailed     = "cashflowfake: scenario write failed"

	// Same source and failed status the accounts sync writes to import_jobs
	// (running and completed are shared with build.go).
	sourceAccounts = "pluggy_accounts"
	jobFailed      = "failed"

	// Older than the 24-hour stale threshold, with margin.
	staleAge = 48 * time.Hour

	pluggyStatusLoginError = "LOGIN_ERROR"
	fakeFailDetail         = "fake accounts sync failure"
	fakeRunningDetail      = "fake accounts sync in progress"
	fakeHealthError        = "fake health check failure"

	insertJobSQL   = `INSERT INTO import_jobs(source, status, detail, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`
	ageJobsSQL     = `UPDATE import_jobs SET created_at = ?, updated_at = ? WHERE source = ? AND status = ?`
	breakItemSQL   = `UPDATE pluggy_items SET connector_name = ?, status = ?, health_error = ? WHERE item_id = ?`
	stampFormatRFC = time.RFC3339

	// The second bank account starts three months back, on the tenth.
	partialMonthsBack   = 3
	partialFirstDay     = 10
	partialSecondDay    = 20
	partialAmountCents  = int64(-5000)
	partialAccountName  = "Fake Savings Account"
	partialTxIDFormat   = "fake-tx-partial-%04d"
	partialAccountSQL   = `INSERT INTO accounts(id, item_id, type, subtype, name, currency, synced_at, history_complete_at, history_first_complete_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`
	fakePartialAccount  = "fake-acc-bank-partial"
	fakeSavingsCategory = catEatingOut

	txStatusPending = "PENDING"
	txStatusPosted  = "POSTED"

	// A pending card purchase with an installment plan, dated later this month.
	dueNowCents       = int64(15000)
	dueNowTxID        = "fake-tx-due-now"
	dueNowLabel       = "due now installment"
	dueNowCategory    = catShopping
	dueNowInstallment = 2
	dueNowTotal       = 3
	installmentSQL    = `UPDATE transactions SET installment_number = ?, total_installments = ? WHERE id = ?`
)

// ParseScenario returns the scenario named s, or the unknown-scenario error.
func ParseScenario(s string) (Scenario, error) {
	sc := Scenario(s)
	switch sc {
	case ScenarioHealthy, ScenarioFailed, ScenarioRunning, ScenarioStale, ScenarioUnhealthy,
		ScenarioItemOnly, ScenarioPartialAccounts, ScenarioDueNow, ScenarioReview, ScenarioRules, ScenarioInvested, ScenarioIncome, ScenarioInvestments, ScenarioHistory,
		ScenarioProviderOff, ScenarioProviderNotReady, ScenarioProviderReady, ScenarioProviderMissingRate, ScenarioProviderWarned:
		return sc, nil
	}
	return "", errors.New(errUnknownScenario)
}

// Apply changes the built database into the named sync state. now is the
// clock the timestamps are written relative to. healthy changes nothing.
// A failed row insert returns errApplyFailed rather than panicking.
func Apply(ctx context.Context, database *sql.DB, scenario Scenario, now time.Time) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New(errApplyFailed)
		}
	}()
	switch scenario {
	case ScenarioHealthy:
		return nil
	case ScenarioFailed:
		return insertJob(ctx, database, jobFailed, fakeFailDetail, now)
	case ScenarioRunning:
		return insertJob(ctx, database, jobRunning, fakeRunningDetail, now)
	case ScenarioStale:
		old := now.Add(-staleAge).UTC().Format(stampFormatRFC)
		if _, err := database.ExecContext(ctx, ageJobsSQL, old, old, sourceAccounts, jobCompleted); err != nil {
			return fmt.Errorf("cashflowfake: age completed jobs: %w", err)
		}
		return nil
	case ScenarioUnhealthy:
		if err := insertJob(ctx, database, jobFailed, fakeFailDetail, now); err != nil {
			return err
		}
		return breakItem(ctx, database)
	case ScenarioItemOnly:
		return breakItem(ctx, database)
	case ScenarioPartialAccounts:
		return addPartialAccount(ctx, database, now)
	case ScenarioDueNow:
		return addDueNow(ctx, database, now)
	case ScenarioReview:
		return addReview(ctx, database, now)
	case ScenarioRules:
		if err := addReview(ctx, database, now); err != nil {
			return err
		}
		return addRulesRows(ctx, database, now)
	case ScenarioInvested:
		return addInvested(ctx, database, now)
	case ScenarioIncome:
		return addIncome(ctx, database, now)
	case ScenarioInvestments:
		return addInvestments(ctx, database, now)
	case ScenarioHistory:
		if err := addInvestments(ctx, database, now); err != nil {
			return err
		}
		return addSnapshots(ctx, database, now)
	case ScenarioProviderOff:
		return nil
	case ScenarioProviderNotReady, ScenarioProviderReady, ScenarioProviderMissingRate, ScenarioProviderWarned:
		return addProvider(ctx, database, scenario, now)
	}
	return errors.New(errUnknownScenario)
}

func insertJob(ctx context.Context, database *sql.DB, status, detail string, now time.Time) error {
	stamp := now.UTC().Format(stampFormatRFC)
	if _, err := database.ExecContext(ctx, insertJobSQL, sourceAccounts, status, detail, stamp, stamp); err != nil {
		return fmt.Errorf("cashflowfake: insert %s job: %w", status, err)
	}
	return nil
}

// breakItem gives the first fake item a failing status and health error, so
// the summary lists it under the fake connector name.
func breakItem(ctx context.Context, database *sql.DB) error {
	res, err := database.ExecContext(ctx, breakItemSQL, fakeBankName, pluggyStatusLoginError, fakeHealthError, fakeItemBank)
	if err != nil {
		return fmt.Errorf("cashflowfake: break item: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New(errNoFakeItem)
	}
	return nil
}

// addPartialAccount adds a second bank account under the fake bank item whose
// history starts on the tenth of the month three months before now. Months
// before that have it out of coverage, so accounts_covered falls short of
// accounts_in_scope there.
func addPartialAccount(ctx context.Context, database *sql.DB, now time.Time) error {
	today := now.In(brt)
	first := time.Date(today.Year(), today.Month()-partialMonthsBack, partialFirstDay, 0, 0, 0, 0, brt)
	stamp := first.AddDate(0, 0, 1).UTC().Format(stampFormatRFC)
	if _, err := database.ExecContext(ctx, partialAccountSQL, fakePartialAccount, fakeItemBank,
		accountType, subtypeChk, partialAccountName, fakeCurrency, stamp, stamp, stamp); err != nil {
		return fmt.Errorf("cashflowfake: insert partial account: %w", err)
	}

	h := &buildHelper{}
	seq := 0
	for m := first; !m.After(today); m = m.AddDate(0, 1, 0) {
		for _, day := range []int{partialFirstDay, partialSecondDay} {
			date := time.Date(m.Year(), m.Month(), day, 0, 0, 0, 0, brt)
			if date.After(today) {
				continue
			}
			seq++
			row := testfixture.Row{
				ID:               fmt.Sprintf(partialTxIDFormat, seq),
				AccountID:        fakePartialAccount,
				Date:             date.Format(time.DateOnly),
				Description:      testfixture.Description("savings transfer"),
				Amount:           float64(partialAmountCents) / centsPerUnit,
				Type:             debitType,
				Status:           txStatusPosted,
				PluggyCategoryID: fakeSavingsCategory,
			}
			if err := testfixture.InsertTransaction(h, database, row); err != nil {
				return fmt.Errorf("cashflowfake: insert partial row: %w", err)
			}
		}
	}
	return nil
}

// addDueNow inserts a pending card purchase with an installment plan, dated on
// the last day of the current month. That day is later than today, so the
// classifier keeps the row committed and it lands in committed.due_now.
func addDueNow(ctx context.Context, database *sql.DB, now time.Time) error {
	date, err := dueNowDate(now.In(brt))
	if err != nil {
		return err
	}
	row := testfixture.Row{
		ID:               dueNowTxID,
		AccountID:        fakeAccCard,
		Date:             date.Format(time.DateOnly),
		Description:      testfixture.Description(dueNowLabel),
		Amount:           float64(dueNowCents) / centsPerUnit,
		Type:             debitType,
		Status:           txStatusPending,
		PluggyCategoryID: dueNowCategory,
	}
	if err := testfixture.InsertTransaction(&buildHelper{}, database, row); err != nil {
		return fmt.Errorf("cashflowfake: insert due-now row: %w", err)
	}
	if _, err := database.ExecContext(ctx, installmentSQL, dueNowInstallment, dueNowTotal, dueNowTxID); err != nil {
		return fmt.Errorf("cashflowfake: set due-now installment: %w", err)
	}
	return nil
}

// dueNowDate is the last day of today's month. It fails on that day itself,
// because no later day exists in the month for a committed row.
func dueNowDate(today time.Time) (time.Time, error) {
	last := time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, brt)
	if today.Day() >= last.Day() {
		return time.Time{}, errors.New(errNoLaterDay)
	}
	return last, nil
}
