package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"strconv"
)

// The raw query repeats the classifier's inputs on purpose: a conservation check
// that reused the classifier could not catch a row the classifier drops or moves.
const (
	cashflowRawSumsSQL = `SELECT t.account_id, t.date, a.type, t.amount, t.amount_account_currency, o.month_offset, t.currency, a.currency, a.item_id
		FROM transactions t
		JOIN accounts a ON a.id = t.account_id
		LEFT JOIN transaction_overrides o ON o.transaction_id = t.id
		WHERE a.item_id IN (%s)
		AND a.item_id <> ?
		AND (a.item_id = ? OR NOT EXISTS (SELECT 1 FROM accounts f WHERE f.item_id = a.item_id AND f.currency NOT IN ('', 'BRL')))`
	// The conversion re-reads the rate of the row's day with its own query: the same rule as the loader's lookup,
	// written again so a lookup bug shows up as a mismatch.
	cashflowRawRateSQL = `SELECT date, buy FROM fx_rates
		WHERE currency = ? AND date <= ? AND date >= date(?, '-7 days')
		ORDER BY date DESC LIMIT 1`
	// The raw path re-derives the month shift instead of calling the classifier's
	// cashflowMonthOffset. Only cashflowCentavos and cashflowEffectiveDate are shared.
	cashflowRawShiftBack    = -1
	cashflowRawShiftForward = 1
	cashflowConservationMsg = "cash flow conservation failed"
)

// cashflowKnownBuckets is the closed set of buckets the classifier can return.
var cashflowKnownBuckets = map[cashflowBucket]bool{
	bucketIncome:           true,
	bucketSpending:         true,
	bucketMove:             true,
	bucketInvestmentIncome: true,
	bucketNotCounted:       true,
	bucketCommitted:        true,
}

type cashflowAccountMonth struct {
	AccountID, Month string
}

type cashflowSum struct {
	Cents int64
	Rows  int
}

// cashflowBucketTotals sums each month's cents per bucket across all in-scope accounts.
func cashflowBucketTotals(rows []cashflowClassified) map[string]map[cashflowBucket]int64 {
	out := map[string]map[cashflowBucket]int64{}
	for _, r := range rows {
		buckets := out[r.Result.EffectiveMonth]
		if buckets == nil {
			buckets = map[cashflowBucket]int64{}
			out[r.Result.EffectiveMonth] = buckets
		}
		buckets[r.Result.Bucket] += r.Result.Cents
	}
	return out
}

// cashflowClassifiedSums totals every known bucket together, per account and effective
// month. Rows with an unknown bucket are left out here and counted by cashflowUnknownBuckets.
func cashflowClassifiedSums(rows []cashflowClassified) map[cashflowAccountMonth]cashflowSum {
	out := map[cashflowAccountMonth]cashflowSum{}
	for _, r := range rows {
		if !cashflowKnownBuckets[r.Result.Bucket] || r.Result.NoAmount {
			continue
		}
		key := cashflowAccountMonth{AccountID: r.Input.Row.AccountID, Month: r.Result.EffectiveMonth}
		s := out[key]
		s.Cents += r.Result.Cents
		s.Rows++
		out[key] = s
	}
	return out
}

// cashflowRawSums reads each in-scope row with plain SQL and derives its cents and month
// without the classifier. Scope matches loadCashflow: no configured items means no rows.
func (s *Service) cashflowRawSums(ctx context.Context) (map[cashflowAccountMonth]cashflowSum, error) {
	state, err := s.providerStateOn(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	return s.cashflowRawSumsOn(ctx, s.DB, state)
}

// cashflowRawSumsOn is cashflowRawSums over q with the state the loader used, so both sides decide alike.
func (s *Service) cashflowRawSumsOn(ctx context.Context, q cashflowRowsQuerier, state providerState) (map[cashflowAccountMonth]cashflowSum, error) {
	out := map[cashflowAccountMonth]cashflowSum{}
	items := s.Config.PluggyItemIDs
	if len(items) == 0 {
		return out, nil
	}
	placeholders, args := cashflowInScope(items)
	// The held-out provider item is excluded here too, with the same decision as loadCashflowScope. "" excludes nothing.
	// The active item is the one exception to the foreign-account exclusion, as in the loader.
	args = append(args, state.Held, state.Active)
	rows, err := q.QueryContext(ctx, fmt.Sprintf(cashflowRawSumsSQL, placeholders), args...)
	if err != nil {
		return nil, fmt.Errorf("query cashflow raw sums: %w", err)
	}
	var raw []cashflowRawRow
	for rows.Next() {
		var r cashflowRawRow
		var itemID string
		if err := rows.Scan(&r.accountID, &r.date, &r.accountType, &r.amount, &r.amountAccount, &r.monthOffset, &r.rowCurrency, &r.accountCurrency, &itemID); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan cashflow raw sum: %w", err)
		}
		r.activeForeign = state.Active != "" && itemID == state.Active && r.accountCurrency != defaultCurrency
		raw = append(raw, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("iterate cashflow raw sums: %w", err)
	}
	_ = rows.Close()
	for _, r := range raw {
		cents, ok, err := s.cashflowRawRowCents(ctx, q, r)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if r.accountType == accountTypeCredit {
			cents = -cents
		}
		month, _ := cashflowEffectiveDate(r.date, cashflowRawOffset(r.monthOffset))
		key := cashflowAccountMonth{AccountID: r.accountID, Month: month}
		sum := out[key]
		sum.Cents += cents
		sum.Rows++
		out[key] = sum
	}
	return out, nil
}

// cashflowRawRow is one row as the conservation query reads it, before any conversion.
type cashflowRawRow struct {
	accountID, date, accountType string
	amount                       float64
	amountAccount                sql.NullFloat64
	monthOffset                  sql.NullInt64
	rowCurrency, accountCurrency string
	// The row is of the active provider item in an account that is not in reais.
	activeForeign bool
}

// cashflowRawRowCents is the row's reais amount in centavos, before the credit sign. ok is false when it has none.
// Independent of cashflowReaisAmount on purpose: the same rule, written again. A BRL account's account amount is
// reais; otherwise only a reais row counts at its own amount, and a dollar row of a foreign account is converted.
func (s *Service) cashflowRawRowCents(ctx context.Context, q cashflowRowsQuerier, r cashflowRawRow) (int64, bool, error) {
	if r.activeForeign {
		switch r.rowCurrency {
		case defaultCurrency:
			return cashflowCentavos(r.amount), true, nil
		case fxDollarCurrency:
			// An account with no currency is unknown: its dollar row has no reais amount, as the loader says.
			if r.accountCurrency == "" {
				return 0, false, nil
			}
			return cashflowRawDollarCents(ctx, q, r.date, r.amount)
		}
		return 0, false, nil
	}
	rowIsReais := r.rowCurrency == "" || r.rowCurrency == defaultCurrency
	accountIsReais := r.accountCurrency == "" || r.accountCurrency == defaultCurrency
	switch {
	case accountIsReais && r.amountAccount.Valid:
		return cashflowCentavos(r.amountAccount.Float64), true, nil
	case rowIsReais:
		return cashflowCentavos(r.amount), true, nil
	case !accountIsReais && r.rowCurrency == fxDollarCurrency:
		return cashflowRawDollarCents(ctx, q, r.date, r.amount)
	}
	return 0, false, nil
}

// cashflowRawDollarCents converts a dollar amount with the rate of its day, or the latest one within 7 days before it.
// The product is split into whole centavos and a remainder; half away from zero is decided on the remainder.
func cashflowRawDollarCents(ctx context.Context, q cashflowRowsQuerier, date string, amount float64) (int64, bool, error) {
	var rateDay, buy string
	err := q.QueryRowContext(ctx, cashflowRawRateSQL, fxDollarCurrency, date, date).Scan(&rateDay, &buy)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("read cashflow raw rate: %w", err)
	}
	a, okA := new(big.Rat).SetString(strconv.FormatFloat(amount, 'f', -1, 64))
	b, okB := new(big.Rat).SetString(buy)
	if !okA || !okB {
		return 0, false, errCashflowConvertRange
	}
	scaled := new(big.Rat).Mul(a, b)
	scaled.Mul(scaled, big.NewRat(100, 1))
	num, den := scaled.Num(), scaled.Denom()
	whole, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	if new(big.Int).Mul(new(big.Int).Abs(rem), big.NewInt(2)).Cmp(den) >= 0 {
		whole.Add(whole, big.NewInt(int64(scaled.Sign())))
	}
	if !whole.IsInt64() {
		return 0, false, errCashflowConvertRange
	}
	return whole.Int64(), true, nil
}

// cashflowRawOffset keeps only the shifts the owner can set; anything else means no shift.
func cashflowRawOffset(v sql.NullInt64) int {
	if v.Valid && (v.Int64 == cashflowRawShiftBack || v.Int64 == cashflowRawShiftForward) {
		return int(v.Int64)
	}
	return 0
}

// cashflowUnknownBuckets counts rows whose bucket is not one of the classifier's buckets.
func cashflowUnknownBuckets(rows []cashflowClassified) int {
	n := 0
	for _, r := range rows {
		if !cashflowKnownBuckets[r.Result.Bucket] {
			n++
		}
	}
	return n
}

// cashflowConservation compares the two sums per account-month and fails on any row with
// an unknown bucket. The error names only how many account-months differ, never amounts or ids.
func cashflowConservation(classified []cashflowClassified, raw map[cashflowAccountMonth]cashflowSum) error {
	got := cashflowClassifiedSums(classified)
	keys := make(map[cashflowAccountMonth]struct{}, len(got)+len(raw))
	for k := range got {
		keys[k] = struct{}{}
	}
	for k := range raw {
		keys[k] = struct{}{}
	}
	mismatched := cashflowUnknownBuckets(classified)
	for k := range keys {
		g, gOK := got[k]
		r, rOK := raw[k]
		if !gOK || !rOK || g != r {
			mismatched++
		}
	}
	if mismatched > 0 {
		return fmt.Errorf("%s: %d account-months differ", cashflowConservationMsg, mismatched)
	}
	return nil
}
