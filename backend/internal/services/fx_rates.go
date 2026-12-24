package services

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

// fxRate is one day's buy rate. Buy is the exact decimal text the Central Bank
// sent; it is never parsed into a float.
type fxRate struct {
	Date string
	Buy  string
}

// fxCoverage holds the first day asked for and the newest rate returned.
type fxCoverage struct {
	FirstDay string
	LastDay  string
}

// fxLookup is the rate used for a day. Final stays false until a rate dated on
// or after that day is stored.
type fxLookup struct {
	Buy   string
	Date  string
	Final bool
}

// errFxInvalid is fixed text: the offending value is never included.
var errFxInvalid = errors.New("exchange rate reply invalid")

// errFxIncomplete refuses a backwards reply that stops before the covered range.
var errFxIncomplete = errors.New("exchange rate reply incomplete")

var fxDecimalPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// fxReader is what the lookups need: *sql.DB or *sql.Tx.
type fxReader interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func validFxDay(day string) bool {
	parsed, err := time.Parse("2006-01-02", day)
	return err == nil && parsed.Format("2006-01-02") == day
}

// validFxBuy accepts plain decimal text that is not zero. Exponents and signs are refused.
func validFxBuy(buy string) bool {
	return fxDecimalPattern.MatchString(buy) && strings.Trim(buy, "0.") != ""
}

// storeFxRates saves the rates of one fetch and extends the currency's
// coverage in one transaction. A stored rate is never replaced, and no day
// inside the covered range is inserted later, so a final rate never moves. An
// empty reply changes nothing. A backwards reply must reach the last covered
// day, or nothing is stored. The last covered day is the newest rate returned,
// so a day published later is still fetched; the first covered day moves back
// to requestedFrom but the last day never moves backwards.
func (s *Service) storeFxRates(ctx context.Context, currency, requestedFrom string, rates []fxRate) error {
	if len(rates) == 0 {
		return nil
	}
	if !validFxDay(requestedFrom) {
		return errFxInvalid
	}
	newest := ""
	for _, r := range rates {
		if !validFxDay(r.Date) || !validFxBuy(r.Buy) {
			return errFxInvalid
		}
		if r.Date > newest {
			newest = r.Date
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	cov, covered, err := readFxCoverage(ctx, tx, currency)
	if err != nil {
		return err
	}
	if covered && requestedFrom < cov.FirstDay && newest < cov.LastDay {
		return errFxIncomplete
	}
	for _, r := range rates {
		if covered && r.Date >= cov.FirstDay && r.Date <= cov.LastDay {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO fx_rates (currency, date, buy) VALUES (?, ?, ?)`,
			currency, r.Date, r.Buy); err != nil {
			return err
		}
	}
	next := fxCoverage{FirstDay: requestedFrom, LastDay: newest}
	if covered {
		if cov.FirstDay < next.FirstDay {
			next.FirstDay = cov.FirstDay
		}
		if cov.LastDay > next.LastDay {
			next.LastDay = cov.LastDay
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO fx_rate_coverage (currency, first_day, last_day) VALUES (?, ?, ?)
		ON CONFLICT(currency) DO UPDATE SET first_day = excluded.first_day, last_day = excluded.last_day`,
		currency, next.FirstDay, next.LastDay); err != nil {
		return err
	}
	return tx.Commit()
}

// readFxCoverage reports the coverage of a currency; ok is false when nothing is covered yet.
func readFxCoverage(ctx context.Context, q fxReader, currency string) (fxCoverage, bool, error) {
	var cov fxCoverage
	err := q.QueryRowContext(ctx,
		`SELECT first_day, last_day FROM fx_rate_coverage WHERE currency = ?`, currency,
	).Scan(&cov.FirstDay, &cov.LastDay)
	if errors.Is(err, sql.ErrNoRows) {
		return fxCoverage{}, false, nil
	}
	if err != nil {
		return fxCoverage{}, false, err
	}
	return cov, true, nil
}

// fxRateFor returns the rate of day: its own rate, else the latest one dated
// up to 7 days before it. ok is false when neither exists (the row has no amount).
func fxRateFor(ctx context.Context, q fxReader, currency, day string) (fxLookup, bool, error) {
	if !validFxDay(day) {
		return fxLookup{}, false, errFxInvalid
	}
	var l fxLookup
	err := q.QueryRowContext(ctx,
		`SELECT date, buy FROM fx_rates
		WHERE currency = ? AND date <= ? AND date >= date(?, '-7 days')
		ORDER BY date DESC LIMIT 1`,
		currency, day, day,
	).Scan(&l.Date, &l.Buy)
	if errors.Is(err, sql.ErrNoRows) {
		return fxLookup{}, false, nil
	}
	if err != nil {
		return fxLookup{}, false, err
	}
	var later int
	if err := q.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM fx_rates WHERE currency = ? AND date >= ?)`, currency, day,
	).Scan(&later); err != nil {
		return fxLookup{}, false, err
	}
	l.Final = later == 1
	return l, true, nil
}
