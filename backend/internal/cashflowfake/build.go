// Package cashflowfake builds a local SQLite database with fake cash flow
// data. It runs the real accounts sync against an in-process fake Pluggy
// server, so the rows reach the database through the same code the API uses.
package cashflowfake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Options selects the database file and the day the data is generated up to.
// Today's calendar date is used as is; it is not converted to a zone.
type Options struct {
	DBPath string
	Today  time.Time
}

// EnvVar is one environment setting the API needs to read the built database.
type EnvVar struct {
	Name  string
	Value string
}

// Result is where the database is and the settings that point the API at it.
type Result struct {
	DBPath string
	Env    []EnvVar
}

// envWithout returns Env minus the variables with the given names. The data
// is unchanged, so the API started with the result sees that setting absent.
func (r Result) envWithout(names ...string) []EnvVar {
	drop := make(map[string]struct{}, len(names))
	for _, n := range names {
		drop[n] = struct{}{}
	}
	var out []EnvVar
	for _, e := range r.Env {
		if _, ok := drop[e.Name]; !ok {
			out = append(out, e)
		}
	}
	return out
}

// EnvOmitting returns Env without the reserve and/or the liquidity tickers,
// as selected by the flags.
func (r Result) EnvOmitting(noReserve, noLiquidity bool) []EnvVar {
	var names []string
	if noReserve {
		names = append(names, envReserve)
	}
	if noLiquidity {
		names = append(names, envLiquidityTickers)
	}
	return r.envWithout(names...)
}

// Names of the cash flow settings that envWithout can drop.
const (
	envReserve          = "CASHFLOW_RESERVE_BRL"
	envLiquidityTickers = "CASHFLOW_LIQUIDITY_TICKERS"
	envItemIDs          = "PLUGGY_ITEM_IDS"
)

// syncJob runs one accounts sync to completion. A variable so a test can
// inject a failure after the database file exists.
var syncJob = runSync

const (
	errExists    = "cashflowfake: database file already exists"
	errPathURI   = "cashflowfake: database path must be a plain file path"
	errRunFailed = "cashflowfake: sync did not complete"

	envDatabaseURL       = "DATABASE_URL"
	envAuthJWTSecret     = "AUTH_JWT_SECRET"
	envAuthCookieSecure  = "AUTH_COOKIE_SECURE"
	envSalaryISPBs       = "CASHFLOW_SALARY_ISPBS"
	envProviderCompanies = "CASHFLOW_PROVIDER_COMPANY_IDS"
	envProviderISPBs     = "CASHFLOW_PROVIDER_ISPBS"
	envConnectedISPBs    = "CASHFLOW_CONNECTED_ISPBS"
	envMarketplaceISPBs  = "CASHFLOW_MARKETPLACE_ISPBS"
	envLiquidityMarkers  = "CASHFLOW_LIQUIDITY_MARKERS"

	fakeLiquidityTicker = "FAKELIQ"
	// No base row carries this text, so it only has to be set for the
	// liquidity_markers_missing warning to stay off.
	fakeLiquidityMarker = "FAKELIQMARK"
	fakeReserveBRL      = "80000"
	fakeReserveCents    = 8000000

	fakeJWTSecret = "fake-local-jwt-secret-0123456789abcdef"
	fakeItemBank  = "fake-item-bank"
	fakeItemCard  = "fake-item-card"
	fakeAccBank   = "fake-acc-bank"
	fakeAccCard   = "fake-acc-card"
	fakeTaxNumber = "11111111111"
	fakeSalaryCat = "fake-cat-salary"

	fakeSalaryISPB      = "12345678"
	fakeProviderCompany = "12345678000190"
	fakeProviderISPB    = "23456789"
	fakeConnectedISPB   = "34567890"
	fakeMarketplaceISPB = "45678901"

	fakeBankName = "Fake Bank"
	fakeCardName = "Fake Card"
	fakeCurrency = "BRL"

	classSamePerson = "same_person_transfer"
	mapInsertSQL    = `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES (?, ?, ?)`
	stampSQL        = `UPDATE accounts SET history_first_complete_at = ? WHERE id = ?`
	jobStatusSQL    = `SELECT status, COALESCE(detail,'') FROM import_jobs WHERE id = ?`
	historyStamp    = "2000-01-01T00:00:00Z"
	jobRunning      = "running"
	jobCompleted    = "completed"
	jobPollEvery    = 20 * time.Millisecond
	jobPollTimeout  = 60 * time.Second
	monthsBack      = 14
	centsPerUnit    = 100.0
	brtOffsetSecs   = -3 * 60 * 60
	creditType      = "CREDIT"
	debitType       = "DEBIT"
	categoryNoOwner = ""
)

var brt = time.FixedZone("BRT", brtOffsetSecs)

// ParseToday reads a YYYY-MM-DD day in Brazil time, or returns now in Brazil
// time when s is empty.
func ParseToday(s string) (time.Time, error) {
	if s == "" {
		return time.Now().In(brt), nil
	}
	return time.ParseInLocation(time.DateOnly, s, brt)
}

// Build creates the database at opts.DBPath, which must not exist, and fills
// it by running the accounts sync against the fake Pluggy server.
func Build(ctx context.Context, opts Options) (res Result, err error) {
	database, err := createDB(opts.DBPath)
	if err != nil {
		return Result{}, err
	}
	// Runs after the recover below, so a failed build closes the file and
	// then removes it. A refused create returns before this point and keeps
	// the file it found.
	defer func() {
		_ = database.Close()
		if err != nil {
			_ = os.Remove(opts.DBPath)
		}
	}()

	cfg := buildConfig()
	if _, err := db.ResetHistoryOnSourceChange(database, cfg.Cashflow.SourceComplete(), cfg.Cashflow.SourceFingerprint()); err != nil {
		return Result{}, fmt.Errorf("cashflowfake: history reset: %w", err)
	}
	if err := insertCategoryMap(database); err != nil {
		return Result{}, err
	}

	h := &buildHelper{}
	defer h.runCleanups()
	defer func() {
		if r := recover(); r != nil {
			res, err = Result{}, fmt.Errorf("%s: %v", errRunFailed, r)
		}
	}()
	fake := testfixture.NewFakePluggy(h)
	cfg.PluggyBaseURL = fake.URL()
	loadFake(h, fake, opts.Today)

	service := services.New(database, cfg)
	if err := syncJob(ctx, database, service); err != nil {
		return Result{}, err
	}
	// The first sync stamps the history start with the real clock, which
	// leaves no past month complete. The stamp is moved back so the summary
	// shows full months; a second sync keeps the earliest stamp.
	for _, id := range []string{fakeAccBank, fakeAccCard} {
		if _, err := database.Exec(stampSQL, historyStamp, id); err != nil {
			return Result{}, fmt.Errorf("cashflowfake: set history start: %w", err)
		}
	}
	if err := syncJob(ctx, database, service); err != nil {
		return Result{}, err
	}
	if err := writeLiquiditySnapshots(database, opts.Today); err != nil {
		return Result{}, err
	}

	return Result{DBPath: opts.DBPath, Env: envFor(opts.DBPath, cfg)}, nil
}

func createDB(path string) (*sql.DB, error) {
	// The create and the driver's open must name the same file; the driver reads a query or a file: URI.
	if strings.ContainsRune(path, '?') || strings.HasPrefix(path, "file:") {
		return nil, errors.New(errPathURI)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, errors.New(errExists)
		}
		return nil, fmt.Errorf("cashflowfake: create database: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("cashflowfake: create database: %w", err)
	}
	database, err := db.OpenSQLite(path)
	if err != nil {
		return nil, fmt.Errorf("cashflowfake: open database: %w", err)
	}
	if err := db.Migrate(database); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("cashflowfake: migrate: %w", err)
	}
	return database, nil
}

func buildConfig() config.Config {
	reserve := int64(fakeReserveCents)
	return config.Config{
		DefaultUserID:      1,
		AuthJWTSecret:      fakeJWTSecret,
		AuthJWTExpiry:      time.Hour,
		PluggyClientID:     testfixture.FakePluggyClientID,
		PluggyClientSecret: testfixture.FakePluggyClientSecret,
		PluggyItemIDs:      []string{fakeItemBank, fakeItemCard},
		Cashflow: config.CashflowConfig{
			SalaryISPBs:        []string{fakeSalaryISPB},
			ProviderCompanyIDs: []string{fakeProviderCompany},
			ProviderISPBs:      []string{fakeProviderISPB},
			ConnectedISPBs:     []string{fakeConnectedISPB},
			MarketplaceISPBs:   []string{fakeMarketplaceISPB},
			LiquidityTickers:   []string{fakeLiquidityTicker},
			LiquidityMarkers:   []string{fakeLiquidityMarker},
			ReserveCents:       &reserve,
		},
	}
}

func insertCategoryMap(database *sql.DB) error {
	if _, err := database.Exec(mapInsertSQL, fakeSalaryCat, classSamePerson, categoryNoOwner); err != nil {
		return fmt.Errorf("cashflowfake: insert category map: %w", err)
	}
	return nil
}

func runSync(ctx context.Context, database *sql.DB, service *services.Service) error {
	job, err := service.ImportPluggyAccounts(ctx)
	if err != nil {
		return fmt.Errorf("cashflowfake: start sync: %w", err)
	}
	deadline := time.Now().Add(jobPollTimeout)
	for {
		var status, detail string
		if err := database.QueryRowContext(ctx, jobStatusSQL, job.ID).Scan(&status, &detail); err != nil {
			return fmt.Errorf("cashflowfake: load sync job: %w", err)
		}
		if status == jobCompleted {
			return nil
		}
		if status != jobRunning {
			return fmt.Errorf("%s: status %q detail %q", errRunFailed, status, detail)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s: still running after %s", errRunFailed, jobPollTimeout)
		}
		time.Sleep(jobPollEvery)
	}
}

func envFor(path string, cfg config.Config) []EnvVar {
	return []EnvVar{
		{Name: envDatabaseURL, Value: path},
		{Name: envAuthJWTSecret, Value: cfg.AuthJWTSecret},
		// Local plain HTTP: browsers do not keep Secure cookies from an http:// address.
		{Name: envAuthCookieSecure, Value: "false"},
		{Name: envSalaryISPBs, Value: fakeSalaryISPB},
		{Name: envProviderCompanies, Value: fakeProviderCompany},
		{Name: envProviderISPBs, Value: fakeProviderISPB},
		{Name: envConnectedISPBs, Value: fakeConnectedISPB},
		{Name: envMarketplaceISPBs, Value: fakeMarketplaceISPB},
		{Name: envItemIDs, Value: strings.Join(cfg.PluggyItemIDs, ",")},
		{Name: envLiquidityTickers, Value: strings.Join(cfg.Cashflow.LiquidityTickers, ",")},
		{Name: envLiquidityMarkers, Value: fakeLiquidityMarker},
		{Name: envReserve, Value: fakeReserveBRL},
	}
}

// buildHelper satisfies testfixture.FakePluggyHelper outside a test. Fatalf
// panics. Recovery covers only the goroutine that called Build or Apply; a
// Fatalf inside the fake server's handler is recovered by net/http and
// surfaces as a failed request.
type buildHelper struct {
	cleanups []func()
}

func (h *buildHelper) Helper() {}

func (h *buildHelper) Fatalf(format string, args ...any) {
	panic(fmt.Sprintf(format, args...))
}

func (h *buildHelper) Cleanup(fn func()) { h.cleanups = append(h.cleanups, fn) }

func (h *buildHelper) runCleanups() {
	for i := len(h.cleanups) - 1; i >= 0; i-- {
		h.cleanups[i]()
	}
}
