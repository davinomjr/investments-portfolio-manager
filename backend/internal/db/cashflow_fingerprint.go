package db

import (
	"database/sql"
	"errors"
	"log"
)

const sourceFingerprintKey = "source_fingerprint"

// ResetHistoryOnSourceChange clears history_complete_at on every account when
// the stored source fingerprint differs from fingerprint, so the next sync
// refetches full history. It does nothing when complete is false, so an
// incomplete configuration never overwrites the stored fingerprint. Only the
// completion stamp is cleared; history_first_complete_at, overrides and
// transactions are left alone. It reports whether a reset happened.
func ResetHistoryOnSourceChange(database *sql.DB, complete bool, fingerprint string) (bool, error) {
	if !complete {
		return false, nil
	}
	tx, err := database.Begin()
	if err != nil {
		return false, errors.New("cashflow: begin history reset")
	}
	defer func() { _ = tx.Rollback() }()

	var stored string
	err = tx.QueryRow(`SELECT value FROM cashflow_meta WHERE key = ?`, sourceFingerprintKey).Scan(&stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, errors.New("cashflow: read source fingerprint")
	}
	if err == nil && stored == fingerprint {
		return false, nil
	}

	if _, err := tx.Exec(`UPDATE accounts SET history_complete_at = NULL`); err != nil {
		return false, errors.New("cashflow: clear history completion")
	}
	if _, err := tx.Exec(`INSERT INTO cashflow_meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, sourceFingerprintKey, fingerprint); err != nil {
		return false, errors.New("cashflow: store source fingerprint")
	}
	if err := tx.Commit(); err != nil {
		return false, errors.New("cashflow: commit history reset")
	}
	log.Print("cashflow: source configuration changed, history will be refetched")
	return true, nil
}
