package cashflowfake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"
)

const (
	sourcePluggy = "pluggy"
	sourceIBKR   = "ibkr"

	// Not listed in PLUGGY_ITEM_IDS, as a connection removed from the settings.
	fakeItemUnlinked = "fake-item-unlinked"

	fakeBroker       = "Fake Broker"
	fakeImportDetail = "fake investment import"

	// The import started this long before it wrote its rows.
	investmentJobLead = time.Minute
	// A lot last written this long ago was not in the latest import.
	finishedLotAge = 48 * time.Hour
	// Average prices are rounded as the import rounds them.
	avgPriceScale = 1e6

	lotStatusActive = "ACTIVE"
	lotRateType     = "CDI"
	lotSubtype      = "CDB"

	investmentJobSQL = `INSERT INTO import_jobs(source, status, detail, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`
	assetSQL         = `INSERT INTO assets(ticker, asset_type, currency) VALUES(?, ?, ?)`
	assetNameSQL     = `INSERT INTO asset_metadata(asset_id, company_name, last_updated) VALUES(?, ?, ?)`
	positionSQL      = `INSERT INTO positions(user_id, asset_id, quantity, avg_price, avg_price_manual, broker, source, last_updated, hidden)
		VALUES(1, ?, ?, ?, ?, ?, ?, ?, ?)`
	assetQuoteSQL = `INSERT INTO asset_quotes(asset_id, last_price, previous_close, currency, fetched_at) VALUES(?, ?, ?, ?, ?)`
	lotSQL        = `INSERT INTO fixed_income_lots(id, item_id, position_ticker, name, subtype, issuer, issue_date, due_date,
		amount_original, amount, balance, rate, rate_type, status, synced_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
)

// fakePosition is one holding. A zero last means no stored price, and a zero
// typed means the average price was not entered by hand.
type fakePosition struct {
	ticker, name, assetType, currency, source, broker string
	quantity, avg, typed, last, previous              float64
	hidden                                            bool
}

// fakeLot is one deposit. A zero original is stored as absent.
type fakeLot struct {
	id, item, ticker, status string
	original, balance        float64
	finished                 bool
}

func fakePositions() []fakePosition {
	treasuryAvg := math.Round((3000+4000.55)/2.37*avgPriceScale) / avgPriceScale
	return []fakePosition{
		{ticker: "FAKS3", name: "Fake Stock", assetType: "stock", currency: fakeCurrency, source: sourcePluggy, broker: fakeBroker, quantity: 100, avg: 31.10, last: 32.40, previous: 31.90},
		{ticker: "FAKT4", name: "Fake Typed Stock", assetType: "stock", currency: fakeCurrency, source: sourcePluggy, quantity: 250, avg: 18.75, typed: 18.75, last: 21.30, previous: 21.00},
		{ticker: "FAKN3", name: "Fake Unpriced Stock", assetType: "stock", currency: fakeCurrency, source: sourcePluggy, quantity: 40, avg: 12.00},
		{ticker: "FAKF11", name: "Fake Property Fund", assetType: "fii", currency: fakeCurrency, source: sourcePluggy, quantity: 33, avg: 97.20, last: 101.15, previous: 100.80},
		{ticker: "FAKM11", name: "Fake Mixed Fund", assetType: "etf_or_fii", currency: fakeCurrency, source: sourcePluggy, quantity: 12, avg: 88.00, last: 90.50, previous: 90.00},
		{ticker: "FAKE11", name: "Fake Index ETF", assetType: "etf", currency: fakeCurrency, source: sourcePluggy, quantity: 57, avg: 110.40, typed: 110.40, last: 123.45, previous: 122.00},
		{ticker: "FAKB34", name: "Fake Foreign Receipt", assetType: "bdr", currency: fakeCurrency, source: sourcePluggy, quantity: 21, avg: 54.30, last: 61.20, previous: 60.10, hidden: true},
		{ticker: "FAKE FUND ALPHA", name: "Fake Fund Alpha", assetType: "fund", currency: fakeCurrency, source: sourcePluggy, quantity: 1500.5, avg: 1.85, last: 2.02},
		{ticker: "FAKEOTHER", name: "Fake Other Holding", assetType: "other", currency: fakeCurrency, source: sourcePluggy, quantity: 3, avg: 400.00, last: 410.00, previous: 405.00},
		{ticker: "TDIPCA2035", name: "Tesouro IPCA+ 2035", assetType: "government_bond", currency: fakeCurrency, source: sourcePluggy, quantity: 2.37, avg: treasuryAvg, last: 3150.00, previous: 3150.00},
		{ticker: "CDBFAKEBANK", name: "CDB Fake Bank", assetType: "fixed_income", currency: fakeCurrency, source: sourcePluggy, quantity: 1, avg: 8000.00, last: 8900.00},
		{ticker: "LCIFAKEBANK", name: "LCI Fake Bank", assetType: "fixed_income", currency: fakeCurrency, source: sourcePluggy, quantity: 1, avg: 1200.00, last: 1260.00},
		// The import uses the current balance as cost when there is no original amount.
		{ticker: "CDBFAKENOORIGINAL", name: "CDB Fake No Original", assetType: "fixed_income", currency: fakeCurrency, source: sourcePluggy, quantity: 1, avg: 2100.00, last: 2100.00},
		// 500 of the cost comes from an investment with no id, which has no lot.
		{ticker: "CDBFAKEMIXED", name: "CDB Fake Mixed", assetType: "fixed_income", currency: fakeCurrency, source: sourcePluggy, quantity: 1, avg: 1500.00, last: 1620.00},
		{ticker: "FKUS", name: "Fake US Company", assetType: "international_stock", currency: fakeDollarCurrency, source: sourceIBKR, broker: fakeBroker, quantity: 15, avg: 180.25, last: 201.50, previous: 199.00},
		{ticker: "FKIE", name: "Fake World ETF", assetType: "international_etf", currency: fakeDollarCurrency, source: sourceIBKR, broker: fakeBroker, quantity: 8.5, avg: 95.60, last: 104.20, previous: 103.00},
		{ticker: "FKBOND", name: "Fake Dollar Bond", assetType: "international_bond", currency: fakeDollarCurrency, source: sourceIBKR, broker: fakeBroker, quantity: 10, avg: 98.00},
	}
}

func fakeLots() []fakeLot {
	return []fakeLot{
		{id: "fake-lot-td-1", item: fakeItemBank, ticker: "TDIPCA2035", status: lotStatusActive, original: 3000.00, balance: 3300.00},
		{id: "fake-lot-td-2", item: fakeItemBank, ticker: "TDIPCA2035", status: lotStatusActive, original: 4000.55, balance: 4165.50},
		{id: "fake-lot-cdb-1", item: fakeItemBank, ticker: "CDBFAKEBANK", status: lotStatusActive, original: 5000.00, balance: 5600.00},
		{id: "fake-lot-cdb-2", item: fakeItemCard, ticker: "CDBFAKEBANK", status: lotStatusActive, original: 3000.00, balance: 3300.00},
		// These three are not part of the position.
		{id: "fake-lot-cdb-unlinked", item: fakeItemUnlinked, ticker: "CDBFAKEBANK", status: lotStatusActive, original: 700.00, balance: 710.00},
		{id: "fake-lot-cdb-skipped", item: fakeItemProvider, ticker: "CDBFAKEBANK", status: lotStatusActive, original: 900.00, balance: 910.00},
		{id: "fake-lot-cdb-finished", item: fakeItemBank, ticker: "CDBFAKEBANK", status: lotStatusActive, original: 1100.00, balance: 1150.00, finished: true},
		{id: "fake-lot-lci-empty-status", item: fakeItemBank, ticker: "LCIFAKEBANK", original: 1200.00, balance: 1260.00},
		{id: "fake-lot-no-original", item: fakeItemBank, ticker: "CDBFAKENOORIGINAL", status: lotStatusActive, balance: 2100.00},
		{id: "fake-lot-mixed", item: fakeItemBank, ticker: "CDBFAKEMIXED", status: lotStatusActive, original: 1000.00, balance: 1080.00},
	}
}

// addInvestments seeds the provider account, the positions with their stored
// prices, the deposits and one completed import of each investment source.
func addInvestments(ctx context.Context, database *sql.DB, now time.Time) error {
	if err := addProvider(ctx, database, ScenarioProviderReady, now); err != nil {
		return err
	}
	stamp := func(t time.Time) string { return t.UTC().Format(stampFormatRFC) }
	exec := func(q string, args ...any) (sql.Result, error) {
		res, err := database.ExecContext(ctx, q, args...)
		if err != nil {
			return nil, fmt.Errorf("cashflowfake: insert investments: %w", err)
		}
		return res, nil
	}
	for _, source := range []string{sourcePluggy, sourceIBKR} {
		if _, err := exec(investmentJobSQL, source, jobCompleted, fakeImportDetail, stamp(now.Add(-investmentJobLead)), stamp(now)); err != nil {
			return err
		}
	}
	for i, p := range fakePositions() {
		res, err := exec(assetSQL, p.ticker, p.assetType, p.currency)
		if err != nil {
			return err
		}
		assetID, err := res.LastInsertId()
		if err != nil {
			return errors.New(errApplyFailed)
		}
		if _, err := exec(assetNameSQL, assetID, p.name, stamp(now)); err != nil {
			return err
		}
		var typed, broker any
		if p.typed > 0 {
			typed = p.typed
		}
		if p.broker != "" {
			broker = p.broker
		}
		// Distinct times keep the page's order the same on every run.
		updated := stamp(now.Add(-time.Duration(i) * time.Second))
		if _, err := exec(positionSQL, assetID, p.quantity, p.avg, typed, broker, p.source, updated, p.hidden); err != nil {
			return err
		}
		if p.last == 0 {
			continue
		}
		var previous any
		if p.previous > 0 {
			previous = p.previous
		}
		if _, err := exec(assetQuoteSQL, assetID, p.last, previous, p.currency, stamp(now)); err != nil {
			return err
		}
	}
	today := now.In(brt)
	issued := today.AddDate(-1, 0, 0).Format(time.DateOnly)
	due := today.AddDate(2, 0, 0).Format(time.DateOnly)
	for _, l := range fakeLots() {
		var original any
		if l.original > 0 {
			original = l.original
		}
		synced := now
		if l.finished {
			synced = now.Add(-finishedLotAge)
		}
		if _, err := exec(lotSQL, l.id, l.item, l.ticker, l.ticker, lotSubtype, fakeBankName, issued, due,
			original, l.balance, l.balance, 100.0, lotRateType, l.status, stamp(synced)); err != nil {
			return err
		}
	}
	return nil
}
