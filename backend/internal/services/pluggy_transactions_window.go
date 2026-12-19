package services

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

// pluggyNow returns the current time from the injectable clock (see Service.now):
// the injected function when set, time.Now otherwise.
func (s *Service) pluggyNow() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// pluggyRunStamp returns the run stamp for a Pluggy accounts sync: the
// injectable clock in UTC, formatted as RFC3339 with whole seconds — the
// RFC3339 layout has no fractional-second field, so any nanoseconds in the
// clock value are dropped. Callers generate one stamp per job and pass it to
// the per-account writes, which store it as synced_at; the PENDING cleanup
// compares synced_at as text, so every stamp must share this exact format.
func (s *Service) pluggyRunStamp() string {
	return s.pluggyNow().UTC().Format(time.RFC3339)
}

// errPluggyTransactionsRunStamp marks a runAt that is not a valid run stamp
// (see syncPluggyAccountTransactions). It is fixed text only: the offending
// value is never included.
var errPluggyTransactionsRunStamp = errors.New("pluggy transactions window: invalid run stamp")

// errPluggyTransactionsWindow marks a failure of the pre-fetch window
// lookups (history_complete_at, oldest PENDING). It is distinct from
// errPluggyTransactionsUpsert, which covers the write transaction: the
// underlying driver error is never wrapped or returned, because it could
// carry SQL/driver detail that must not reach job details.
var errPluggyTransactionsWindow = errors.New("pluggy transactions window lookup failed")

// pluggyTxSyncResult reports what one account's transactions sync did.
// Processed is the number of records mapped and written in the write
// transaction (0 when that transaction was rolled back); records repeating
// an id within one fetch are counted per occurrence, so Processed can
// exceed the number of distinct rows stored. SkippedNoID is the id-less
// records skipped while mapping, Deleted the stale PENDING rows removed —
// only on a fetch that finished without error. FullHistory and DateFrom
// describe the window that was fetched: DateFrom is "" on a full history.
// HistoryRecorded is true when a successful full-history fetch updated an
// accounts row (history_complete_at was set); it is false on a windowed
// fetch, on a failed fetch, when no accounts row exists to update, and
// when the write was rolled back.
type pluggyTxSyncResult struct {
	Processed       int
	SkippedNoID     int
	Deleted         int
	FullHistory     bool
	DateFrom        string
	HistoryRecorded bool
}

// pluggyTxWindowDateFrom computes the windowed dateFrom: the earlier of
// today in BRT minus 60 days and oldestPending (the date of the oldest
// stored PENDING transaction for the account, "" when there is none). Today
// is the BRT calendar day of now (snapshotLocation), so 02:30Z is still the
// previous BRT day and 03:30Z is the new one. Dates are YYYY-MM-DD, so the
// lexicographic comparison is chronological.
func pluggyTxWindowDateFrom(now time.Time, oldestPending string) string {
	candidate := now.In(snapshotLocation).AddDate(0, 0, -60).Format("2006-01-02")
	if oldestPending != "" && oldestPending < candidate {
		return oldestPending
	}
	return candidate
}

// syncPluggyAccountTransactions fetches and writes one account's
// transactions for a single sync run.
//
// runAt must be a valid run stamp — UTC RFC3339 with whole seconds, no
// offset and no fractional part, i.e. time.RFC3339 parses it and formatting
// the parsed value back as UTC RFC3339 reproduces it exactly — otherwise
// the function returns errPluggyTransactionsRunStamp before any lookup or
// fetch. Two runs in the same second, or a clock that goes backwards, only
// delay cleanup: rows with synced_at >= runAt survive the PENDING delete.
//
// Window: when the account has no history_complete_at (no accounts row, or
// NULL/empty), this is a full-history fetch (no dateFrom). Otherwise the
// window starts at min(today_BRT − 60d, the oldest stored PENDING date for
// this account) — an old PENDING row keeps the window reaching back to it,
// so a later run always covers it. There is no dateTo. The two pre-fetch
// lookups behind this (history_complete_at, oldest PENDING) report failures
// as errPluggyTransactionsWindow, distinct from the write sentinel.
//
// The fetch returns every page read so far together with its error
// (fetchPluggyTransactionPages); whatever it returned is upserted in ONE
// database transaction for this account, fetch error or not, so pages read
// before a mid-cursor failure are kept as real data. That write transaction
// (begin, upsert, delete, history update, commit) runs under
// context.WithoutCancel(ctx): it is short and local, and using the caller's
// context would lose the pages already read when the fetch failed on a
// timeout or cancellation — the write then returns the real fetch error
// (e.g. "GET /v2/transactions: context canceled"), not a DB sentinel. On
// any DB error the whole transaction rolls back (no rows, no deletes,
// history_complete_at untouched) and the error is the sentinel
// errPluggyTransactionsUpsert — never the driver error text.
//
// Only when the fetch finished without error does the same transaction,
// after the upsert, delete this account's stale PENDING rows: rows still
// PENDING, not re-upserted by this run (synced_at < runAt — rows written by
// this run carry synced_at = runAt and always survive), and, on a windowed
// fetch, dated on or after dateFrom (no date bound on a full history). The
// date bound is never narrower than the oldest stored PENDING (dateFrom is
// at most that date), so it is a safety bound, not a filter in practice.
// POSTED rows are never deleted and other accounts are never touched. A
// successful full-history fetch then sets history_complete_at = runAt in
// the same transaction; a windowed fetch leaves it unchanged.
//
// On a fetch error nothing is deleted and history_complete_at is not set or
// changed, the pages read are committed, and the function returns the
// result plus the fetch error (endpoint + status / fixed text only, from
// fetchPluggyTransactionPages) so the caller marks the account failed.
//
// transaction_overrides is never read or written here: an override on a
// deleted PENDING transaction survives, including when the same id is later
// re-added. No error from this function carries record content, a
// description, a document, an account id or a URL.
func (s *Service) syncPluggyAccountTransactions(ctx context.Context, client *http.Client, apiKey, accountID string, own map[string]struct{}, runAt string) (pluggyTxSyncResult, error) {
	result := pluggyTxSyncResult{}

	// Validate the run stamp at entry, before any lookup or fetch: it must
	// be UTC RFC3339 with whole seconds, reproduced exactly by formatting
	// the parsed value back. Anything else (a fraction, a non-UTC offset,
	// an empty or non-time value) would silently corrupt the synced_at
	// text comparisons the cleanup relies on.
	parsedRunAt, err := time.Parse(time.RFC3339, runAt)
	if err != nil || parsedRunAt.UTC().Format(time.RFC3339) != runAt {
		return result, errPluggyTransactionsRunStamp
	}

	// Window: no accounts row, or a NULL/empty history_complete_at, means
	// full history (the accounts phase of a real sync creates the row
	// before transactions are fetched; the UPDATE below is then a no-op
	// when no row exists yet).
	var historyCompleteAt sql.NullString
	err = s.DB.QueryRowContext(ctx, `SELECT history_complete_at FROM accounts WHERE id = ?`, accountID).Scan(&historyCompleteAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, errPluggyTransactionsWindow
	}
	fullHistory := errors.Is(err, sql.ErrNoRows) || !historyCompleteAt.Valid || strings.TrimSpace(historyCompleteAt.String) == ""
	result.FullHistory = fullHistory
	if fullHistory {
		result.DateFrom = ""
	} else {
		var oldestPending sql.NullString
		if err := s.DB.QueryRowContext(ctx, `SELECT MIN(date) FROM transactions WHERE account_id = ? AND status = 'PENDING'`, accountID).Scan(&oldestPending); err != nil {
			return result, errPluggyTransactionsWindow
		}
		oldest := ""
		if oldestPending.Valid {
			oldest = oldestPending.String
		}
		result.DateFrom = pluggyTxWindowDateFrom(s.pluggyNow(), oldest)
	}

	// Fetch every page (or as many as were read before a failure).
	raws, fetchErr := s.fetchPluggyTransactionPages(ctx, client, apiKey, accountID, result.DateFrom)

	// The write is short and local, and it must survive a caller timeout or
	// cancellation that cut the fetch short: run it without cancellation so
	// the pages already read are still upserted and the caller sees the
	// real fetch error above, not a DB sentinel caused by the dead context.
	writeCtx := context.WithoutCancel(ctx)
	tx, err := s.DB.BeginTx(writeCtx, nil)
	if err != nil {
		return result, errPluggyTransactionsUpsert
	}
	defer tx.Rollback()

	skippedNoID, upsertErr := upsertPluggyTransactions(writeCtx, tx, accountID, raws, own, runAt)
	result.SkippedNoID = skippedNoID
	if upsertErr != nil {
		// The transaction rolls back: nothing was written for this
		// account. A decode failure is the fixed-text
		// errPluggyTransactionInvalid from the mapping layer; any DB
		// failure is reported as the sentinel only.
		if errors.Is(upsertErr, errPluggyTransactionInvalid) {
			return result, upsertErr
		}
		return result, errPluggyTransactionsUpsert
	}
	result.Processed = len(raws) - skippedNoID

	if fetchErr == nil {
		// Full success only: remove stale PENDING rows in this same
		// transaction. The synced_at < runAt guard is what keeps rows
		// upserted by this run (synced_at = runAt) alive; the status
		// guard keeps POSTED rows forever; account_id keeps other
		// accounts untouched.
		var res sql.Result
		var deleteErr error
		if result.DateFrom != "" {
			res, deleteErr = tx.ExecContext(writeCtx, `DELETE FROM transactions WHERE account_id = ? AND status = 'PENDING' AND synced_at < ? AND date >= ?`, accountID, runAt, result.DateFrom)
		} else {
			res, deleteErr = tx.ExecContext(writeCtx, `DELETE FROM transactions WHERE account_id = ? AND status = 'PENDING' AND synced_at < ?`, accountID, runAt)
		}
		if deleteErr != nil {
			result.Processed = 0
			result.Deleted = 0
			result.HistoryRecorded = false
			return result, errPluggyTransactionsUpsert
		}
		deleted, err := res.RowsAffected()
		if err != nil {
			result.Processed = 0
			result.Deleted = 0
			result.HistoryRecorded = false
			return result, errPluggyTransactionsUpsert
		}
		result.Deleted = int(deleted)

		if result.FullHistory {
			res, err := tx.ExecContext(writeCtx, `UPDATE accounts SET history_complete_at = ? WHERE id = ?`, runAt, accountID)
			if err != nil {
				result.Processed = 0
				result.Deleted = 0
				result.HistoryRecorded = false
				return result, errPluggyTransactionsUpsert
			}
			affected, err := res.RowsAffected()
			if err != nil {
				result.Processed = 0
				result.Deleted = 0
				result.HistoryRecorded = false
				return result, errPluggyTransactionsUpsert
			}
			// Exactly one row (the account's own) means the history was
			// recorded; zero means there was no row to update.
			result.HistoryRecorded = affected == 1
		}
	}

	if err := tx.Commit(); err != nil {
		result.Processed = 0
		result.Deleted = 0
		result.HistoryRecorded = false
		return result, errPluggyTransactionsUpsert
	}

	if fetchErr != nil {
		// Pages read before the failure are committed above, but
		// nothing was deleted and history_complete_at was not touched.
		result.Deleted = 0
		return result, fetchErr
	}
	return result, nil
}
