package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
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

// ErrCashflowRuleInvalid is the fixed refusal of a malformed or refused rule body.
var ErrCashflowRuleInvalid error = errRuleInvalid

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
// MonthSet with a nil or zero MonthOffset clears the row's stored offset, as PATCH does; without MonthSet the offset is kept.
type CashflowRuleDraft struct {
	Match       string
	AccountType config.RuleAccountType
	Direction   config.RuleDirection
	Class       string
	ClassSet    bool
	Category    string
	CategorySet bool
	MoveType    config.RuleMoveType

	NewCategory    string
	NewCategorySet bool

	TransactionID    string
	TransactionIDSet bool
	MonthSet         bool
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
		return rejection.Error(), http.StatusConflict, true
	}
	return rejection.Error(), http.StatusBadRequest, true
}

// ParseCashflowRuleBody decodes a rule save as one JSON object. Unknown keys, repeated keys, wrong types
// and trailing data are an error, and so is a result object with an unknown key.
func ParseCashflowRuleBody(body []byte) (CashflowRuleDraft, error) {
	top, err := cashflowStrictObject(body, "match", "account_type", "direction", "result", "new_category", "transaction_id", "month_offset")
	if err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	var d CashflowRuleDraft
	match, err := cashflowRequiredString(top, "match")
	if err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	d.Match = match
	account, err := cashflowRequiredString(top, "account_type")
	if err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	d.AccountType = config.RuleAccountType(account)
	direction, err := cashflowOptionalString(top, "direction")
	if err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	d.Direction = config.RuleDirection(direction)
	if err := cashflowParseResult(top, &d); err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	if d.NewCategory, d.NewCategorySet, err = cashflowOptionalStringSet(top, "new_category"); err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	if d.TransactionID, d.TransactionIDSet, err = cashflowOptionalStringSet(top, "transaction_id"); err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	if raw, ok := top["month_offset"]; ok {
		d.MonthSet = true
		if string(raw) != "null" {
			var v int
			if err := json.Unmarshal(raw, &v); err != nil {
				return CashflowRuleDraft{}, errRuleInvalid
			}
			d.MonthOffset = &v
		}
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
	move, err := cashflowOptionalString(res, "move_type")
	d.MoveType = config.RuleMoveType(move)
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
// manual edit and sets its month offset, all in one SQL transaction. The row must follow the new rule:
// without that, the save writes nothing and answers errRuleNotDecided.
func (s *Service) CreateCashflowRule(ctx context.Context, d CashflowRuleDraft) (models.CashflowRuleCreated, error) {
	return s.createCashflowRule(ctx, d, nil)
}

// createCashflowRule runs beforeLock, when set, between the request and the write lock; tests use it to
// land a sync or an edit there.
func (s *Service) createCashflowRule(ctx context.Context, d CashflowRuleDraft, beforeLock func()) (models.CashflowRuleCreated, error) {
	if d.MonthSet && !d.TransactionIDSet {
		return models.CashflowRuleCreated{}, errRuleInvalid
	}
	if d.MonthOffset != nil && (*d.MonthOffset < cashflowRuleMonthMin || *d.MonthOffset > cashflowRuleMonthMax) {
		return models.CashflowRuleCreated{}, errRuleInvalid
	}
	// A masked match would show other text than the owner typed, and it must not carry tax IDs.
	if piimask.Description(d.Match) != d.Match {
		return models.CashflowRuleCreated{}, errRuleInvalid
	}
	if beforeLock != nil {
		beforeLock()
	}
	return s.writeCashflowRuleTx(ctx, d)
}

// writeCashflowRuleTx takes the write lock first. Everything the save judges is read after the lock, on the
// locked connection, and so is the response, so nothing is reloaded after the commit.
func (s *Service) writeCashflowRuleTx(ctx context.Context, d CashflowRuleDraft) (models.CashflowRuleCreated, error) {
	// A client cancel mid-transaction would leave the lock held, so everything under it ignores cancellation.
	ctx = context.WithoutCancel(ctx)
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return models.CashflowRuleCreated{}, errors.New("open rule connection")
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, cashflowBeginImmediateSQL); err != nil {
		return models.CashflowRuleCreated{}, errors.New("begin rule write")
	}
	created, err := s.applyCashflowRuleLocked(ctx, conn, d)
	if err != nil {
		rollbackCashflowOverride(conn)
		return models.CashflowRuleCreated{}, err
	}
	if _, err := conn.ExecContext(ctx, cashflowCommitSQL); err != nil {
		rollbackCashflowOverride(conn)
		return models.CashflowRuleCreated{}, errors.New("commit rule write")
	}
	return created, nil
}

// applyCashflowRuleLocked holds the write lock. The category is stored first so the reads that follow see it;
// the new rule is judged before anything is written for the row, and the response is read last.
func (s *Service) applyCashflowRuleLocked(ctx context.Context, conn *sql.Conn, d CashflowRuleDraft) (models.CashflowRuleCreated, error) {
	locked := db.CashflowLockedConn{Ctx: ctx, Conn: conn}
	stamp := s.pluggyNow().UTC().Format(time.RFC3339)
	if d.NewCategorySet {
		if err := s.cashflowRuleStep(cashflowRuleStepCategory); err != nil {
			return models.CashflowRuleCreated{}, err
		}
		stored, err := db.InsertNewCashflowOwnerCategory(locked, d.NewCategory, stamp)
		if err != nil {
			return models.CashflowRuleCreated{}, cashflowRuleCategoryError(err)
		}
		if d.CategorySet && strings.TrimSpace(d.Category) != stored {
			return models.CashflowRuleCreated{}, errRuleInvalid
		}
		d.Category, d.CategorySet = stored, true
	}

	data, err := s.loadCashflowOn(ctx, conn)
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	var in cashflowInput
	if d.TransactionIDSet {
		found, ok := cashflowFindInput(data, d.TransactionID)
		if !ok {
			return models.CashflowRuleCreated{}, ErrCashflowTransactionNotFound
		}
		in = found
	}

	id, err := db.NewCashflowRuleID()
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	kinds := cashflowRuleKinds(data)
	fields := config.RuleFields{
		ID:          id,
		Match:       d.Match,
		AccountType: d.AccountType,
		Direction:   d.Direction,
		Class:       d.Class,
		Category:    d.Category,
		MoveType:    d.MoveType,
		HasClass:    d.ClassSet,
		HasCategory: d.CategorySet,
	}
	resolved, problem := db.ValidateCashflowRule(fields, config.RuleFromStore, kinds)
	if problem != "" || !db.CashflowRuleEditable(fields, kinds) {
		return models.CashflowRuleCreated{}, errRuleInvalid
	}
	if d.TransactionIDSet {
		if err := checkRuleDecidesRow(in, resolved, data); err != nil {
			return models.CashflowRuleCreated{}, err
		}
	}

	position, err := db.NextCashflowRulePosition(locked)
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	rule := db.CashflowRule{
		ID: id, Position: position, Match: d.Match, AccountType: string(d.AccountType), Direction: string(d.Direction),
		Class: d.Class, Category: d.Category, MoveType: string(d.MoveType), CreatedAt: stamp,
	}
	if err := s.cashflowRuleStep(cashflowRuleStepRule); err != nil {
		return models.CashflowRuleCreated{}, err
	}
	if err := db.InsertCashflowRule(locked, rule); err != nil {
		return models.CashflowRuleCreated{}, err
	}
	if d.TransactionIDSet {
		if err := s.clearCashflowRuleRow(ctx, conn, d, stamp); err != nil {
			return models.CashflowRuleCreated{}, err
		}
	}
	return s.cashflowRuleResponse(ctx, conn, rule)
}

// cashflowRuleKinds is the category-to-kind map the validator takes, from the locked read.
func cashflowRuleKinds(data cashflowData) map[string]string {
	kinds := make(map[string]string, len(data.SpendingCategories)+len(data.IncomeCategories))
	for name := range data.SpendingCategories {
		kinds[name] = kindSpending
	}
	for name := range data.IncomeCategories {
		kinds[name] = kindIncome
	}
	return kinds
}

// checkRuleDecidesRow classifies the row as if posted, with its manual edit cleared and the new rule
// newest. The save goes ahead only when that rule takes the row.
func checkRuleDecidesRow(in cashflowInput, resolved db.ResolvedCashflowRule, data cashflowData) error {
	rules := append([]db.ResolvedCashflowRule{resolved}, data.Rules...)
	probe := in
	probe.Override = nil
	probe.Row.Status = txStatusPosted
	probe.SpendingCategories, probe.IncomeCategories = data.SpendingCategories, data.IncomeCategories
	probe.Rules = rules
	won, ok := cashflowRuleFor(probe)
	if !ok || won.Rule.ID != resolved.Rule.ID {
		return errRuleNotDecided
	}
	return nil
}

// clearCashflowRuleRow clears the row's category, kind, move type and review mark and keeps its month offset.
// A requested month offset then replaces it; zero or null removes it. A row left with nothing is deleted.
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
	if !d.MonthSet {
		return nil
	}
	next.MonthOffset = nil
	if d.MonthOffset != nil && *d.MonthOffset != 0 {
		month := *d.MonthOffset
		next.MonthOffset = &month
	}
	if err := s.cashflowRuleStep(cashflowRuleStepMonth); err != nil {
		return err
	}
	return writeCashflowOverrideLocked(ctx, conn, d.TransactionID, next, next.MonthOffset == nil, stamp)
}

// cashflowRuleResponse reads the state after the writes, on the same locked connection, so the counts
// describe the saved rule and cannot fail after the commit.
func (s *Service) cashflowRuleResponse(ctx context.Context, conn *sql.Conn, rule db.CashflowRule) (models.CashflowRuleCreated, error) {
	after, err := s.loadCashflowOn(ctx, conn)
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	classified := after.classifyAll()
	stats := cashflowRuleStatsByID(classified)
	view := models.CashflowRuleView{
		ID:          rule.ID,
		Match:       rule.Match,
		AccountType: rule.AccountType,
		Direction:   rule.Direction,
		Class:       rule.Class,
		Category:    rule.Category,
		MoveType:    rule.MoveType,
		Revision:    1,
		// The save takes only shapes the form can edit, so the rule is editable.
		Editable: true,
	}
	if n := stats[rule.ID]; n.Count > 0 {
		view.Count = n.Count
		last := n.Last
		view.LastMatchDate = &last
	}
	var counts models.CashflowRuleCounts
	for _, c := range after.cashflowRuleCounts(classified) {
		if c.ID == rule.ID {
			counts = c
		}
	}
	return models.CashflowRuleCreated{Rule: view, Counts: counts}, nil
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
