package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
)

// CashflowLockedConn runs the cashflowQuerier methods on one connection that already holds the write lock.
// The pool has a single connection, so a write inside the lock must not reach for the pool.
type CashflowLockedConn struct {
	Ctx  context.Context
	Conn *sql.Conn
}

// Query runs query on the locked connection.
func (c CashflowLockedConn) Query(query string, args ...any) (*sql.Rows, error) {
	return c.Conn.QueryContext(c.Ctx, query, args...)
}

// Exec runs query on the locked connection.
func (c CashflowLockedConn) Exec(query string, args ...any) (sql.Result, error) {
	return c.Conn.ExecContext(c.Ctx, query, args...)
}

const (
	cashflowNextRulePositionSQL = `SELECT COALESCE(MAX(position), 0) + 1 FROM cashflow_rules`
	cashflowInsertRuleSQL       = `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	cashflowNewRuleRevision = 1
	cashflowRuleIDBytes     = 8
)

// NextCashflowRulePosition returns a position above every stored rule, so the new rule is the newest.
func NextCashflowRulePosition(q cashflowQuerier) (int, error) {
	rows, err := q.Query(cashflowNextRulePositionSQL)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", cashflowListRulesErr, err)
	}
	defer func() { _ = rows.Close() }()
	var pos int
	if !rows.Next() {
		return 0, fmt.Errorf("%s: no position", cashflowListRulesErr)
	}
	if err := rows.Scan(&pos); err != nil {
		return 0, fmt.Errorf("%s: %w", cashflowListRulesErr, err)
	}
	return pos, rows.Err()
}

// NewCashflowRuleID returns an id of the form r-<hex>, which never collides with an imported id.
func NewCashflowRuleID() (string, error) {
	var b [cashflowRuleIDBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("new rule id: %w", err)
	}
	return "r-" + hex.EncodeToString(b[:]), nil
}

// InsertCashflowRule stores a page-made rule at revision 1. createdAt is UTC RFC3339.
func InsertCashflowRule(q cashflowQuerier, r CashflowRule) error {
	if _, err := q.Exec(cashflowInsertRuleSQL, r.ID, r.Position, r.Match, r.AccountType, r.Direction,
		r.Class, r.Category, r.MoveType, cashflowNewRuleRevision, r.CreatedAt); err != nil {
		return fmt.Errorf("insert cashflow rule: %w", err)
	}
	return nil
}
