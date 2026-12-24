package services

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

func (s *Service) pluggyNow() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// The PENDING cleanup compares synced_at as text, so every stamp must use this exact format.
func (s *Service) pluggyRunStamp() string {
	return s.pluggyNow().UTC().Format(time.RFC3339)
}

// Fixed text only: the offending runAt is never included.
var errPluggyTransactionsRunStamp = errors.New("pluggy transactions window: invalid run stamp")

// Driver errors are never wrapped into this or the upsert sentinel: they can carry SQL detail.
var errPluggyTransactionsWindow = errors.New("pluggy transactions window lookup failed")

// Processed counts each written record, so a repeated id counts twice. Processed and HistoryRecorded are zero when the write rolled back.
// Deleted is set only after a fetch without error. DateFrom is "" on a full history.
type pluggyTxSyncResult struct {
	Processed       int
	SkippedNoID     int
	Deleted         int
	FullHistory     bool
	DateFrom        string
	HistoryRecorded bool
}

// pluggyTxWindowDays is the transactions window: a windowed fetch starts this many BRT days back.
const pluggyTxWindowDays = 60

// Returns the earlier of BRT today minus 60 days and the oldest stored PENDING date, so old PENDING rows stay in the window.
// "Today" is the BRT day of now: 02:30Z is still the previous day and 03:30Z the next. Dates are YYYY-MM-DD, so they compare as text.
func pluggyTxWindowDateFrom(now time.Time, oldestPending string) string {
	candidate := now.In(snapshotLocation).AddDate(0, 0, -pluggyTxWindowDays).Format("2006-01-02")
	if oldestPending != "" && oldestPending < candidate {
		return oldestPending
	}
	return candidate
}

// runAt must be an exact run stamp (UTC RFC3339, whole seconds), or the call fails before any query or fetch.
// Rows with synced_at >= runAt survive the PENDING delete, so a same-second rerun or a backwards clock only delays cleanup.
// transaction_overrides is never touched, so an override on a deleted PENDING row survives if the same id is re-added.
func (s *Service) syncPluggyAccountTransactions(ctx context.Context, client *http.Client, apiKey, accountID string, own map[string]struct{}, runAt string) (pluggyTxSyncResult, error) {
	result := pluggyTxSyncResult{}

	// The cleanup compares synced_at as text; a non-canonical runAt would corrupt it.
	parsedRunAt, err := time.Parse(time.RFC3339, runAt)
	if err != nil || parsedRunAt.UTC().Format(time.RFC3339) != runAt {
		return result, errPluggyTransactionsRunStamp
	}

	// No accounts row or an empty history_complete_at means a full fetch.
	// Without an accounts row the UPDATE below is a no-op.
	var historyCompleteAt, lastCompleteFetch sql.NullString
	var itemID string
	err = s.DB.QueryRowContext(ctx, `SELECT history_complete_at, item_id, last_complete_fetch_at FROM accounts WHERE id = ?`, accountID).Scan(&historyCompleteAt, &itemID, &lastCompleteFetch)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, errPluggyTransactionsWindow
	}
	fullHistory := errors.Is(err, sql.ErrNoRows) || !historyCompleteAt.Valid || strings.TrimSpace(historyCompleteAt.String) == ""
	if !fullHistory && s.providerOutageFetch(itemID, lastCompleteFetch) {
		fullHistory = true
	}
	markComplete, err := s.providerFetchMarksComplete(ctx, itemID)
	if err != nil {
		return result, errPluggyTransactionsWindow
	}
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

	raws, fetchErr := s.fetchPluggyTransactionPages(ctx, client, apiKey, accountID, result.DateFrom)

	// The write ignores cancellation: with the caller's dead context, BeginTx would fail and hide the fetch error.
	// Pages already read still need to be committed.
	writeCtx := context.WithoutCancel(ctx)
	tx, err := s.DB.BeginTx(writeCtx, nil)
	if err != nil {
		return result, errPluggyTransactionsUpsert
	}
	defer tx.Rollback()

	// A missing accounts row is not a bank account, so its rows keep source_class "".
	var accountType string
	err = tx.QueryRowContext(writeCtx, `SELECT type FROM accounts WHERE id = ?`, accountID).Scan(&accountType)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, errPluggyTransactionsWindow
	}
	isBank := strings.EqualFold(accountType, "BANK")

	skippedNoID, upsertErr := upsertPluggyTransactionsForAccount(writeCtx, tx, accountID, isBank, raws, own, s.Config.Cashflow, runAt)
	result.SkippedNoID = skippedNoID
	if upsertErr != nil {
		// Nothing is written for this account. A decode failure keeps its fixed text; any DB failure becomes the sentinel only.
		if errors.Is(upsertErr, errPluggyTransactionInvalid) {
			return result, upsertErr
		}
		return result, errPluggyTransactionsUpsert
	}
	result.Processed = len(raws) - skippedNoID

	if fetchErr == nil {
		// Full success only. The synced_at < runAt guard keeps rows this run upserted, and the status and account_id guards keep POSTED rows and other accounts.
		// A full-history fetch that returns nothing still deletes stale PENDING rows and sets history_complete_at (known gap).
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

		// Recorded on every successful fetch, so the provider outage rule measures days since a fetch that worked, not since a run.
		if markComplete {
			if _, err := tx.ExecContext(writeCtx, `UPDATE accounts SET last_complete_fetch_at = ? WHERE id = ?`, runAt, accountID); err != nil {
				result.Processed = 0
				result.Deleted = 0
				result.HistoryRecorded = false
				return result, errPluggyTransactionsUpsert
			}
		}

		if result.FullHistory && !markComplete {
			// The rows stay, but the next sync must fetch the full history again.
			if _, err := tx.ExecContext(writeCtx, `UPDATE accounts SET history_complete_at = NULL WHERE id = ?`, accountID); err != nil {
				result.Processed = 0
				result.Deleted = 0
				result.HistoryRecorded = false
				return result, errPluggyTransactionsUpsert
			}
		}
		if result.FullHistory && markComplete {
			// COALESCE keeps the first completion stamp; a later full fetch only replaces history_complete_at.
			res, err := tx.ExecContext(writeCtx, `UPDATE accounts SET history_complete_at = ?, history_first_complete_at = COALESCE(history_first_complete_at, ?) WHERE id = ?`, runAt, runAt, accountID)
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
			// Zero rows affected means there was no accounts row to update.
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
		// Pages read before the failure are already committed; nothing was deleted.
		result.Deleted = 0
		return result, fetchErr
	}
	return result, nil
}
