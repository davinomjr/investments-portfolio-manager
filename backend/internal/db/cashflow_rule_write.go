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
	cashflowGetRuleSQL = `SELECT id, position, "match", account_type, direction, class, category, move_type, revision, created_at
		FROM cashflow_rules WHERE id = ?`
	cashflowUpdateRuleSQL = `UPDATE cashflow_rules SET "match" = ?, account_type = ?, direction = ?, class = ?, category = ?,
		move_type = ?, revision = revision + 1 WHERE id = ? AND revision = ?`
	cashflowDeleteRuleSQL = `DELETE FROM cashflow_rules WHERE id = ? AND revision = ?`
	cashflowRuleIDBytes   = 8
)

// CashflowNewRuleRevision is the revision of a rule as first stored; each edit adds one.
const CashflowNewRuleRevision = 1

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
		r.Class, r.Category, r.MoveType, CashflowNewRuleRevision, r.CreatedAt); err != nil {
		return fmt.Errorf("insert cashflow rule: %w", err)
	}
	return nil
}

// GetCashflowRule returns the stored rule with this id; found is false when there is none.
func GetCashflowRule(q cashflowQuerier, id string) (r CashflowRule, found bool, err error) {
	rows, err := q.Query(cashflowGetRuleSQL, id)
	if err != nil {
		return CashflowRule{}, false, fmt.Errorf("%s: %w", cashflowListRulesErr, err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return CashflowRule{}, false, rows.Err()
	}
	if err := rows.Scan(&r.ID, &r.Position, &r.Match, &r.AccountType, &r.Direction,
		&r.Class, &r.Category, &r.MoveType, &r.Revision, &r.CreatedAt); err != nil {
		return CashflowRule{}, false, fmt.Errorf("%s: %w", cashflowListRulesErr, err)
	}
	return r, true, rows.Err()
}

// UpdateCashflowRule rewrites the shape of the rule with r.ID, keeps its position and creation time, and adds
// one to its revision. It reports false when no row has that id at the given revision.
func UpdateCashflowRule(q cashflowQuerier, r CashflowRule, revision int) (bool, error) {
	res, err := q.Exec(cashflowUpdateRuleSQL, r.Match, r.AccountType, r.Direction, r.Class, r.Category,
		r.MoveType, r.ID, revision)
	if err != nil {
		return false, fmt.Errorf("update cashflow rule: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("update cashflow rule: %w", err)
	}
	return n == 1, nil
}

// DeleteCashflowRule removes the rule with this id at the given revision. It reports false when no row matched.
func DeleteCashflowRule(q cashflowQuerier, id string, revision int) (bool, error) {
	res, err := q.Exec(cashflowDeleteRuleSQL, id, revision)
	if err != nil {
		return false, fmt.Errorf("delete cashflow rule: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete cashflow rule: %w", err)
	}
	return n == 1, nil
}
