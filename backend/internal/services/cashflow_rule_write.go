package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/piimask"
)

// cashflowRuleError is a client mistake in a rule save, with its fixed text. It never names the field or the value.
type cashflowRuleError string

func (e cashflowRuleError) Error() string { return string(e) }

const (
	errRuleInvalid      cashflowRuleError = "invalid rule"
	errRuleCategoryName cashflowRuleError = "invalid category name"
	errRuleCategoryTake cashflowRuleError = "category already exists"
	errRuleNotDecided   cashflowRuleError = "rule does not apply to this transaction"
)

// Fault steps of a rule save, in write order. Tests force a failure at each one.
const (
	cashflowRuleStepCategory = "category"
	cashflowRuleStepRule     = "rule"
	cashflowRuleStepClear    = "clear"
	cashflowRuleStepMonth    = "month"
)

// cashflowRuleMonthMin and cashflowRuleMonthMax bound month_offset, as the override does.
const (
	cashflowRuleMonthMin = -1
	cashflowRuleMonthMax = 1
)

// CashflowRuleDraft is a parsed POST /cashflow/rules body. The Set flags tell an absent key from an empty value.
type CashflowRuleDraft struct {
	Match       string
	AccountType string
	Direction   string
	Class       string
	ClassSet    bool
	Category    string
	CategorySet bool
	MoveType    string

	NewCategory    string
	NewCategorySet bool

	TransactionID    string
	TransactionIDSet bool
	MonthOffset      *int
}

// CashflowRuleRejection reports whether err is a client mistake in a rule save: its fixed text and the
// status it answers with. Any other error is a server failure.
func CashflowRuleRejection(err error) (detail string, status int, ok bool) {
	var rejection cashflowRuleError
	if !errors.As(err, &rejection) {
		return "", 0, false
	}
	if rejection == errRuleCategoryTake {
		return rejection.Error(), 409, true
	}
	return rejection.Error(), 400, true
}

// ParseCashflowRuleBody decodes a rule save as one JSON object. Unknown keys, repeated keys, wrong types
// and trailing data are an error, and so is a result object with an unknown key.
func ParseCashflowRuleBody(body []byte) (CashflowRuleDraft, error) {
	top, err := cashflowStrictObject(body, "match", "account_type", "direction", "result", "new_category", "transaction_id", "month_offset")
	if err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	var d CashflowRuleDraft
	if d.Match, err = cashflowRequiredString(top, "match"); err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	if d.AccountType, err = cashflowRequiredString(top, "account_type"); err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	if d.Direction, err = cashflowOptionalString(top, "direction"); err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	if err := cashflowParseResult(top, &d); err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	if d.NewCategory, d.NewCategorySet, err = cashflowOptionalStringSet(top, "new_category"); err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	if d.TransactionID, d.TransactionIDSet, err = cashflowOptionalStringSet(top, "transaction_id"); err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	if raw, ok := top["month_offset"]; ok && string(raw) != "null" {
		var v int
		if err := json.Unmarshal(raw, &v); err != nil {
			return CashflowRuleDraft{}, errRuleInvalid
		}
		d.MonthOffset = &v
	}
	return d, nil
}

func cashflowParseResult(top map[string]json.RawMessage, d *CashflowRuleDraft) error {
	raw, ok := top["result"]
	if !ok || string(raw) == "null" {
		return errRuleInvalid
	}
	res, err := cashflowStrictObject(raw, "class", "category", "move_type")
	if err != nil {
		return err
	}
	if d.Class, d.ClassSet, err = cashflowOptionalStringSet(res, "class"); err != nil {
		return err
	}
	if d.Category, d.CategorySet, err = cashflowOptionalStringSet(res, "category"); err != nil {
		return err
	}
	d.MoveType, err = cashflowOptionalString(res, "move_type")
	return err
}

// cashflowStrictObject decodes body as one JSON object whose keys are all in allowed, each set once.
func cashflowStrictObject(body []byte, allowed ...string) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errRuleInvalid
	}
	out := map[string]json.RawMessage{}
	for dec.More() {
		tok, err := dec.Token()
		key, isKey := tok.(string)
		if err != nil || !isKey || !slices.Contains(allowed, key) || out[key] != nil {
			return nil, errRuleInvalid
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, errRuleInvalid
		}
		out[key] = raw
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, errRuleInvalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errRuleInvalid
	}
	return out, nil
}

func cashflowRequiredString(obj map[string]json.RawMessage, key string) (string, error) {
	raw, ok := obj[key]
	if !ok || string(raw) == "null" {
		return "", errRuleInvalid
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", errRuleInvalid
	}
	return s, nil
}

// cashflowOptionalString reads a string key; absent and null are both the empty string.
func cashflowOptionalString(obj map[string]json.RawMessage, key string) (string, error) {
	s, _, err := cashflowOptionalStringSet(obj, key)
	return s, err
}

// cashflowOptionalStringSet also reports whether the key was present with a string, so "" can be refused later.
func cashflowOptionalStringSet(obj map[string]json.RawMessage, key string) (string, bool, error) {
	raw, ok := obj[key]
	if !ok || string(raw) == "null" {
		return "", false, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false, errRuleInvalid
	}
	return s, true, nil
}

// CreateCashflowRule stores a new rule, newest, and, when a transaction is named, clears that row's
// manual edit and applies its month offset, all in one SQL transaction. The row must follow the new rule:
// without that, the save writes nothing and answers errRuleNotDecided.
func (s *Service) CreateCashflowRule(ctx context.Context, d CashflowRuleDraft) (models.CashflowRuleCreated, error) {
	if d.MonthOffset != nil && (!d.TransactionIDSet || *d.MonthOffset < cashflowRuleMonthMin || *d.MonthOffset > cashflowRuleMonthMax) {
		return models.CashflowRuleCreated{}, errRuleInvalid
	}
	// A masked match would show other text than the owner typed, and it must not carry tax IDs.
	if piimask.Description(d.Match) != d.Match {
		return models.CashflowRuleCreated{}, errRuleInvalid
	}
	var in cashflowInput
	if d.TransactionIDSet {
		data, err := s.loadCashflow(ctx)
		if err != nil {
			return models.CashflowRuleCreated{}, err
		}
		found, ok := cashflowFindInput(data, d.TransactionID)
		if !ok {
			return models.CashflowRuleCreated{}, ErrCashflowTransactionNotFound
		}
		in = found
	}
	stored, editable, err := s.writeCashflowRuleTx(ctx, d, in)
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	classified := data.classifyAll()
	stats := cashflowRuleStatsByID(classified)
	view := models.CashflowRuleView{
		ID:          stored.ID,
		Match:       stored.Match,
		AccountType: stored.AccountType,
		Direction:   stored.Direction,
		Class:       stored.Class,
		Category:    stored.Category,
		MoveType:    stored.MoveType,
		Revision:    1,
		Editable:    editable,
	}
	if n := stats[stored.ID]; n.Count > 0 {
		view.Count = n.Count
		last := n.Last
		view.LastMatchDate = &last
	}
	var counts models.CashflowRuleCounts
	for _, c := range data.cashflowRuleCounts(classified) {
		if c.ID == stored.ID {
			counts = c
		}
	}
	return models.CashflowRuleCreated{Rule: view, Counts: counts}, nil
}

// writeCashflowRuleTx runs the save inside BEGIN IMMEDIATE on one connection. Every read and write in the
// lock goes through that connection, because the pool holds one. It returns the stored rule and whether
// the form can edit it; the connection is released before the caller reads again.
func (s *Service) writeCashflowRuleTx(ctx context.Context, d CashflowRuleDraft, in cashflowInput) (db.CashflowRule, bool, error) {
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return db.CashflowRule{}, false, errors.New("open rule connection")
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return db.CashflowRule{}, false, errors.New("begin rule write")
	}
	rule, editable, err := s.applyCashflowRuleLocked(ctx, conn, d, in)
	if err != nil {
		rollbackCashflowOverride(conn)
		return db.CashflowRule{}, false, err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		rollbackCashflowOverride(conn)
		return db.CashflowRule{}, false, errors.New("commit rule write")
	}
	return rule, editable, nil
}

// applyCashflowRuleLocked holds the write lock. The category is stored first so the names and the rules
// that follow see it; the new rule is judged before anything is written for the row.
func (s *Service) applyCashflowRuleLocked(ctx context.Context, conn *sql.Conn, d CashflowRuleDraft, in cashflowInput) (db.CashflowRule, bool, error) {
	locked := db.CashflowLockedConn{Ctx: ctx, Conn: conn}
	stamp := s.pluggyNow().UTC().Format(time.RFC3339)
	if d.NewCategorySet {
		if err := s.cashflowRuleStep(cashflowRuleStepCategory); err != nil {
			return db.CashflowRule{}, false, err
		}
		stored, err := db.InsertNewCashflowOwnerCategory(locked, d.NewCategory, stamp)
		if err != nil {
			return db.CashflowRule{}, false, cashflowRuleCategoryError(err)
		}
		if d.CategorySet && strings.TrimSpace(d.Category) != stored {
			return db.CashflowRule{}, false, errRuleInvalid
		}
		d.Category, d.CategorySet = stored, true
	}

	spending, income, err := cashflowCategoryKindsOn(ctx, conn)
	if err != nil {
		return db.CashflowRule{}, false, err
	}
	kinds := make(map[string]string, len(spending)+len(income))
	for name := range spending {
		kinds[name] = kindSpending
	}
	for name := range income {
		kinds[name] = kindIncome
	}
	statuses, err := db.LoadCashflowRuleStatuses(ctx, conn)
	if err != nil {
		return db.CashflowRule{}, false, err
	}
	id, err := db.NewCashflowRuleID()
	if err != nil {
		return db.CashflowRule{}, false, err
	}
	fields := config.RuleFields{
		ID:          id,
		Match:       d.Match,
		AccountType: config.RuleAccountType(d.AccountType),
		Direction:   config.RuleDirection(d.Direction),
		Class:       d.Class,
		Category:    d.Category,
		MoveType:    config.RuleMoveType(d.MoveType),
		HasClass:    d.ClassSet,
		HasCategory: d.CategorySet,
	}
	resolved, problem := db.ValidateCashflowRule(fields, config.RuleFromStore, kinds)
	if problem != "" || !db.CashflowRuleEditable(fields, kinds) {
		return db.CashflowRule{}, false, errRuleInvalid
	}

	if d.TransactionIDSet {
		if err := s.checkRuleDecidesRow(in, resolved, statuses, spending, income); err != nil {
			return db.CashflowRule{}, false, err
		}
	}

	position, err := db.NextCashflowRulePosition(locked)
	if err != nil {
		return db.CashflowRule{}, false, err
	}
	rule := db.CashflowRule{
		ID: id, Position: position, Match: d.Match, AccountType: d.AccountType, Direction: d.Direction,
		Class: d.Class, Category: d.Category, MoveType: d.MoveType, CreatedAt: stamp,
	}
	if err := s.cashflowRuleStep(cashflowRuleStepRule); err != nil {
		return db.CashflowRule{}, false, err
	}
	if err := db.InsertCashflowRule(locked, rule); err != nil {
		return db.CashflowRule{}, false, err
	}
	if d.TransactionIDSet {
		if err := s.clearCashflowRuleRow(ctx, conn, d, stamp); err != nil {
			return db.CashflowRule{}, false, err
		}
	}
	return rule, true, nil
}

// checkRuleDecidesRow classifies the row as if posted, with its manual edit cleared and the new rule
// newest. The save goes ahead only when that rule takes the row.
func (s *Service) checkRuleDecidesRow(in cashflowInput, resolved db.ResolvedCashflowRule, statuses []db.CashflowRuleStatus, spending, income map[string]bool) error {
	rules, _ := db.SplitCashflowRules(statuses)
	probe := in
	probe.Override = nil
	probe.Row.Status = txStatusPosted
	probe.SpendingCategories, probe.IncomeCategories = spending, income
	probe.Rules = append([]db.ResolvedCashflowRule{resolved}, rules...)
	won, ok := cashflowRuleFor(probe)
	if !ok || won.Rule.ID != resolved.Rule.ID {
		return errRuleNotDecided
	}
	return nil
}

// clearCashflowRuleRow clears the row's category, kind, move type and review mark, keeps the month
// offset, and then applies the requested month offset. Each write is its own fault step.
func (s *Service) clearCashflowRuleRow(ctx context.Context, conn *sql.Conn, d CashflowRuleDraft, stamp string) error {
	cur, err := readCashflowOverride(ctx, conn, d.TransactionID)
	if err != nil {
		return err
	}
	next := cur
	next.Category = ""
	next.Kind = nil
	next.Reviewed = nil
	next.MoveType = ""
	if err := s.cashflowRuleStep(cashflowRuleStepClear); err != nil {
		return err
	}
	if err := writeCashflowOverrideLocked(ctx, conn, d.TransactionID, next, next.MonthOffset == nil, stamp); err != nil {
		return err
	}
	if d.MonthOffset == nil {
		return nil
	}
	next.MonthOffset = d.MonthOffset
	if err := s.cashflowRuleStep(cashflowRuleStepMonth); err != nil {
		return err
	}
	return writeCashflowOverrideLocked(ctx, conn, d.TransactionID, next, false, stamp)
}

// cashflowRuleStep runs the test fault hook, if set, before a write of the rule save.
func (s *Service) cashflowRuleStep(step string) error {
	if s.cashflowRuleFault == nil {
		return nil
	}
	return s.cashflowRuleFault(step)
}

// cashflowRuleCategoryError maps a category insert failure to the rule save's fixed texts.
func cashflowRuleCategoryError(err error) error {
	var taken *db.CashflowCategoryTakenError
	if errors.As(err, &taken) {
		return errRuleCategoryTake
	}
	if errors.Is(err, db.ErrInvalidCashflowCategoryName) {
		return errRuleCategoryName
	}
	return err
}
