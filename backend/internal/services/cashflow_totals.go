package services

import (
	"context"
	"database/sql"
	"fmt"
)

// The raw query repeats the classifier's inputs on purpose: a conservation check
// that reused the classifier could not catch a row the classifier drops or moves.
const (
	cashflowRawSumsSQL = `SELECT t.account_id, t.date, a.type, t.amount, t.amount_account_currency, o.month_offset, t.currency, a.currency
		FROM transactions t
		JOIN accounts a ON a.id = t.account_id
		LEFT JOIN transaction_overrides o ON o.transaction_id = t.id
		WHERE a.item_id IN (%s)
		AND a.item_id <> ?
		AND NOT EXISTS (SELECT 1 FROM accounts f WHERE f.item_id = a.item_id AND f.currency NOT IN ('', 'BRL'))`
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
	return s.cashflowRawSumsOn(ctx, s.DB)
}

// cashflowRawSumsOn is cashflowRawSums over q, so the summary can run it inside its snapshot.
func (s *Service) cashflowRawSumsOn(ctx context.Context, q cashflowRowsQuerier) (map[cashflowAccountMonth]cashflowSum, error) {
	out := map[cashflowAccountMonth]cashflowSum{}
	items := s.Config.PluggyItemIDs
	if len(items) == 0 {
		return out, nil
	}
	placeholders, args := cashflowInScope(items)
	// The held-out provider item is excluded here too, with the same decision as loadCashflowScope. "" excludes nothing.
	args = append(args, s.providerItemHeld())
	rows, err := q.QueryContext(ctx, fmt.Sprintf(cashflowRawSumsSQL, placeholders), args...)
	if err != nil {
		return nil, fmt.Errorf("query cashflow raw sums: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			accountID, date, accountType string
			amount                       float64
			amountAccount                sql.NullFloat64
			monthOffset                  sql.NullInt64
			rowCurrency, accountCurrency string
		)
		if err := rows.Scan(&accountID, &date, &accountType, &amount, &amountAccount, &monthOffset, &rowCurrency, &accountCurrency); err != nil {
			return nil, fmt.Errorf("scan cashflow raw sum: %w", err)
		}
		// Independent of cashflowReaisAmount on purpose: the same rule, written again.
		// A BRL account's account amount is reais; otherwise only a reais row counts, at its own amount.
		rowIsReais := rowCurrency == "" || rowCurrency == defaultCurrency
		accountIsReais := accountCurrency == "" || accountCurrency == defaultCurrency
		switch {
		case accountIsReais && amountAccount.Valid:
			amount = amountAccount.Float64
		case rowIsReais:
		default:
			continue
		}
		cents := cashflowCentavos(amount)
		if accountType == accountTypeCredit {
			cents = -cents
		}
		month, _ := cashflowEffectiveDate(date, cashflowRawOffset(monthOffset))
		key := cashflowAccountMonth{AccountID: accountID, Month: month}
		sum := out[key]
		sum.Cents += cents
		sum.Rows++
		out[key] = sum
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cashflow raw sums: %w", err)
	}
	return out, nil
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
