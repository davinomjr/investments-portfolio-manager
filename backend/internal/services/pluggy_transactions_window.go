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

// pluggyTxSyncResult reports what one account's transactions sync did.
// Upserted is the number of records upserted (0 when the write was rolled
// back), SkippedNoID the id-less records skipped while mapping, Deleted the
// stale PENDING rows removed — only on a fetch that finished without error.
// FullHistory and DateFrom describe the window that was fetched: DateFrom is
// "" on a full history.
type pluggyTxSyncResult struct {
	Upserted    int
	SkippedNoID int
	Deleted     int
	FullHistory bool
	DateFrom    string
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
// Window: when the account has no history_complete_at (no accounts row, or
// NULL/empty), this is a full-history fetch (no dateFrom). Otherwise the
// window starts at min(today_BRT − 60d, the oldest stored PENDING date for
// this account) — an old PENDING row keeps the window reaching back to it,
// so a later run always covers it. There is no dateTo.
//
// The fetch returns every page read so far together with its error
// (fetchPluggyTransactionPages); whatever it returned is upserted in ONE
// database transaction for this account, fetch error or not, so pages read
// before a mid-cursor failure are kept as real data. On any DB error the
// whole transaction rolls back (no rows, no deletes, history_complete_at
// untouched) and the error is the sentinel errPluggyTransactionsUpsert —
// never the driver error text.
//
// Only when the fetch finished without error does the same transaction,
// after the upsert, delete this account's stale PENDING rows: rows still
// PENDING, not re-upserted by this run (synced_at < runAt — rows written by
// this run carry synced_at = runAt and always survive), and, on a windowed
// fetch, dated on or after dateFrom (no date bound on a full history).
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

	// Window: no accounts row, or a NULL/empty history_complete_at, means
	// full history (the accounts phase of a real sync creates the row
	// before transactions are fetched; the UPDATE below is then a no-op
	// when no row exists yet).
	var historyCompleteAt sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT history_complete_at FROM accounts WHERE id = ?`, accountID).Scan(&historyCompleteAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, errPluggyTransactionsUpsert
	}
	fullHistory := errors.Is(err, sql.ErrNoRows) || !historyCompleteAt.Valid || strings.TrimSpace(historyCompleteAt.String) == ""
	result.FullHistory = fullHistory
	if fullHistory {
		result.DateFrom = ""
	} else {
		var oldestPending sql.NullString
		if err := s.DB.QueryRowContext(ctx, `SELECT MIN(date) FROM transactions WHERE account_id = ? AND status = 'PENDING'`, accountID).Scan(&oldestPending); err != nil {
			return result, errPluggyTransactionsUpsert
		}
		oldest := ""
		if oldestPending.Valid {
			oldest = oldestPending.String
		}
		result.DateFrom = pluggyTxWindowDateFrom(s.pluggyNow(), oldest)
	}

	// Fetch every page (or as many as were read before a failure).
	raws, fetchErr := s.fetchPluggyTransactionPages(ctx, client, apiKey, accountID, result.DateFrom)

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, errPluggyTransactionsUpsert
	}
	defer tx.Rollback()

	skippedNoID, upsertErr := upsertPluggyTransactions(ctx, tx, accountID, raws, own, runAt)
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
	result.Upserted = len(raws) - skippedNoID

	if fetchErr == nil {
		// Full success only: remove stale PENDING rows in this same
		// transaction. The synced_at < runAt guard is what keeps rows
		// upserted by this run (synced_at = runAt) alive; the status
		// guard keeps POSTED rows forever; account_id keeps other
		// accounts untouched.
		var res sql.Result
		var deleteErr error
		if result.DateFrom != "" {
			res, deleteErr = tx.ExecContext(ctx, `DELETE FROM transactions WHERE account_id = ? AND status = 'PENDING' AND synced_at < ? AND date >= ?`, accountID, runAt, result.DateFrom)
		} else {
			res, deleteErr = tx.ExecContext(ctx, `DELETE FROM transactions WHERE account_id = ? AND status = 'PENDING' AND synced_at < ?`, accountID, runAt)
		}
		if deleteErr != nil {
			result.Upserted = 0
			result.Deleted = 0
			return result, errPluggyTransactionsUpsert
		}
		deleted, err := res.RowsAffected()
		if err != nil {
			result.Upserted = 0
			result.Deleted = 0
			return result, errPluggyTransactionsUpsert
		}
		result.Deleted = int(deleted)

		if result.FullHistory {
			if _, err := tx.ExecContext(ctx, `UPDATE accounts SET history_complete_at = ? WHERE id = ?`, runAt, accountID); err != nil {
				result.Upserted = 0
				result.Deleted = 0
				return result, errPluggyTransactionsUpsert
			}
		}
	}

	if err := tx.Commit(); err != nil {
		result.Upserted = 0
		result.Deleted = 0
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
