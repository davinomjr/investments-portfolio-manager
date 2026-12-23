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
	errRuleCategoryUsed cashflowRuleError = "category is in use"
	errRuleNotDecided   cashflowRuleError = "rule does not apply to this transaction"
	errRuleChanged      cashflowRuleError = "rule changed"
)

// Fault steps of a rule or category save, in write order. Tests force a failure at each one.
const (
	cashflowRuleStepCategory       = "category"
	cashflowRuleStepRule           = "rule"
	cashflowRuleStepClear          = "clear"
	cashflowRuleStepMonth          = "month"
	cashflowRuleStepUpdate         = "update"
	cashflowRuleStepDelete         = "delete"
	cashflowRuleStepOverride       = "override"
	cashflowRuleStepCategoryDelete = "category-delete"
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
	if rejection == errRuleCategoryTake || rejection == errRuleCategoryUsed || rejection == errRuleChanged {
		return rejection.Error(), http.StatusConflict, true
	}
	return rejection.Error(), http.StatusBadRequest, true
}

// CashflowRuleEdit is a parsed PUT /cashflow/rules/{id} body. Revision is the revision the client last read.
// An edit takes the form's fields only; the row-level fields of a create do not apply.
type CashflowRuleEdit struct {
	Draft    CashflowRuleDraft
	Revision int
}

// ParseCashflowRuleBody decodes a rule save as one JSON object. Unknown keys, repeated keys, wrong types
// and trailing data are an error, and so is a result object with an unknown key.
func ParseCashflowRuleBody(body []byte) (CashflowRuleDraft, error) {
	top, err := cashflowStrictObject(body, "match", "account_type", "direction", "result", "new_category", "transaction_id", "month_offset")
	if err != nil {
		return CashflowRuleDraft{}, errRuleInvalid
	}
	d, err := cashflowParseRuleFields(top)
	if err != nil {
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

// ParseCashflowRuleEditBody decodes a PUT body: the rule's fields and its revision. It takes no transaction.
func ParseCashflowRuleEditBody(body []byte) (CashflowRuleEdit, error) {
	top, err := cashflowStrictObject(body, "match", "account_type", "direction", "result", "new_category", "revision")
	if err != nil {
		return CashflowRuleEdit{}, errRuleInvalid
	}
	d, err := cashflowParseRuleFields(top)
	if err != nil {
		return CashflowRuleEdit{}, errRuleInvalid
	}
	rev, err := cashflowParseRevision(top)
	if err != nil {
		return CashflowRuleEdit{}, errRuleInvalid
	}
	return CashflowRuleEdit{Draft: d, Revision: rev}, nil
}

// ParseCashflowRuleRevision decodes a DELETE body, which carries only the revision the client last read.
func ParseCashflowRuleRevision(body []byte) (int, error) {
	top, err := cashflowStrictObject(body, "revision")
	if err != nil {
		return 0, errRuleInvalid
	}
	return cashflowParseRevision(top)
}

// cashflowParseRevision reads a required revision, which is a whole number from 1 up.
func cashflowParseRevision(top map[string]json.RawMessage) (int, error) {
	raw, ok := top["revision"]
	if !ok || string(raw) == "null" {
		return 0, errRuleInvalid
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil || v < db.CashflowNewRuleRevision {
		return 0, errRuleInvalid
	}
	return v, nil
}

// cashflowParseRuleFields reads the keys a create and an edit share.
func cashflowParseRuleFields(top map[string]json.RawMessage) (CashflowRuleDraft, error) {
	var d CashflowRuleDraft
	match, err := cashflowRequiredString(top, "match")
	if err != nil {
		return CashflowRuleDraft{}, err
	}
	d.Match = match
	account, err := cashflowRequiredString(top, "account_type")
	if err != nil {
		return CashflowRuleDraft{}, err
	}
	d.AccountType = config.RuleAccountType(account)
	direction, err := cashflowOptionalString(top, "direction")
	if err != nil {
		return CashflowRuleDraft{}, err
	}
	d.Direction = config.RuleDirection(direction)
	if err := cashflowParseResult(top, &d); err != nil {
		return CashflowRuleDraft{}, err
	}
	if d.NewCategory, d.NewCategorySet, err = cashflowOptionalStringSet(top, "new_category"); err != nil {
		return CashflowRuleDraft{}, err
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

// runCashflowRuleTx runs apply under the write lock on one connection, and commits when it returns no error.
// Everything apply judges is read after the lock, and its response is read before the commit, so nothing is
// reloaded after a committed change.
func runCashflowRuleTx[T any](s *Service, ctx context.Context, apply func(*sql.Conn) (T, error)) (T, error) {
	var zero T
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return zero, errors.New("open rule connection")
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, cashflowBeginImmediateSQL); err != nil {
		return zero, errors.New("begin rule write")
	}
	out, err := apply(conn)
	if err != nil {
		rollbackCashflowOverride(conn)
		return zero, err
	}
	if _, err := conn.ExecContext(ctx, cashflowCommitSQL); err != nil {
		rollbackCashflowOverride(conn)
		return zero, errors.New("commit rule write")
	}
	return out, nil
}

// writeCashflowRuleTx takes the write lock first and stores a new rule.
func (s *Service) writeCashflowRuleTx(ctx context.Context, d CashflowRuleDraft) (models.CashflowRuleCreated, error) {
	// A client cancel mid-transaction would leave the lock held, so everything under it ignores cancellation.
	ctx = context.WithoutCancel(ctx)
	return runCashflowRuleTx(s, ctx, func(conn *sql.Conn) (models.CashflowRuleCreated, error) {
		return s.applyCashflowRuleLocked(ctx, conn, d)
	})
}

// UpdateCashflowRule replaces the shape of a stored rule under the write lock. The position stays, the
// revision goes up by one, and nothing is written unless the revision matches and the new shape is one the
// form offers. A missing rule answers ErrCashflowRuleNotFound.
func (s *Service) UpdateCashflowRule(ctx context.Context, id string, e CashflowRuleEdit) (models.CashflowRuleCreated, error) {
	// A client cancel mid-transaction would leave the lock held, so everything under it ignores cancellation.
	ctx = context.WithoutCancel(ctx)
	return runCashflowRuleTx(s, ctx, func(conn *sql.Conn) (models.CashflowRuleCreated, error) {
		return s.applyCashflowRuleUpdateLocked(ctx, conn, id, e)
	})
}

// DeleteCashflowRule removes a stored rule at the revision the client read, whatever its state. Rows it
// decided go back to their classification without it; manual edits are left as they are.
func (s *Service) DeleteCashflowRule(ctx context.Context, id string, revision int) error {
	// A client cancel mid-transaction would leave the lock held, so everything under it ignores cancellation.
	ctx = context.WithoutCancel(ctx)
	_, err := runCashflowRuleTx(s, ctx, func(conn *sql.Conn) (struct{}, error) {
		locked := db.CashflowLockedConn{Ctx: ctx, Conn: conn}
		stored, err := cashflowStoredRuleAt(locked, id, revision)
		if err != nil {
			return struct{}{}, err
		}
		if err := s.cashflowRuleStep(cashflowRuleStepDelete); err != nil {
			return struct{}{}, err
		}
		ok, err := db.DeleteCashflowRule(locked, stored.ID, revision)
		if err != nil {
			return struct{}{}, err
		}
		if !ok {
			return struct{}{}, errRuleChanged
		}
		return struct{}{}, nil
	})
	return err
}

// cashflowStoredRuleAt reads the rule under the lock and checks the revision the client sent.
func cashflowStoredRuleAt(q db.CashflowLockedConn, id string, revision int) (db.CashflowRule, error) {
	stored, found, err := db.GetCashflowRule(q, id)
	if err != nil {
		return db.CashflowRule{}, err
	}
	if !found {
		return db.CashflowRule{}, ErrCashflowRuleNotFound
	}
	if stored.Revision != revision {
		return db.CashflowRule{}, errRuleChanged
	}
	return stored, nil
}

// applyCashflowRuleUpdateLocked holds the write lock. The stored rule is judged first: a missing or stale rule
// writes nothing, and a rule the form cannot show is refused. Then the new shape is checked like a create.
func (s *Service) applyCashflowRuleUpdateLocked(ctx context.Context, conn *sql.Conn, id string, e CashflowRuleEdit) (models.CashflowRuleCreated, error) {
	locked := db.CashflowLockedConn{Ctx: ctx, Conn: conn}
	stored, err := cashflowStoredRuleAt(locked, id, e.Revision)
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	d := e.Draft
	// The PII check applies to new text only: an imported rule with text the mask would change stays editable.
	if d.Match != stored.Match && piimask.Description(d.Match) != d.Match {
		return models.CashflowRuleCreated{}, errRuleInvalid
	}
	// The stored rule is judged before anything is written, so a rule the form cannot show never gets a category.
	before, err := s.loadCashflowOn(ctx, conn)
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	if !db.CashflowStoredRuleEditable(stored, cashflowRuleKinds(before)) {
		return models.CashflowRuleCreated{}, errRuleInvalid
	}
	if err := s.cashflowRuleApplyNewCategory(locked, &d); err != nil {
		return models.CashflowRuleCreated{}, err
	}
	data, err := s.loadCashflowOn(ctx, conn)
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	kinds := cashflowRuleKinds(data)
	fields := config.RuleFields{
		ID: id, Match: d.Match, AccountType: d.AccountType, Direction: d.Direction, Class: d.Class,
		Category: d.Category, MoveType: d.MoveType, HasClass: d.ClassSet, HasCategory: d.CategorySet,
	}
	if _, problem := db.ValidateCashflowRule(fields, config.RuleFromStore, kinds); problem != "" || !db.CashflowRuleEditable(fields, kinds) {
		return models.CashflowRuleCreated{}, errRuleInvalid
	}
	if err := s.cashflowRuleStep(cashflowRuleStepUpdate); err != nil {
		return models.CashflowRuleCreated{}, err
	}
	next := db.CashflowRule{
		ID: id, Position: stored.Position, Match: d.Match, AccountType: string(d.AccountType),
		Direction: string(d.Direction), Class: d.Class, Category: d.Category, MoveType: string(d.MoveType),
		Revision: stored.Revision + 1, CreatedAt: stored.CreatedAt,
	}
	ok, err := db.UpdateCashflowRule(locked, next, e.Revision)
	if err != nil {
		return models.CashflowRuleCreated{}, err
	}
	if !ok {
		return models.CashflowRuleCreated{}, errRuleChanged
	}
	return s.cashflowRuleResponse(ctx, conn, next)
}

// cashflowRuleApplyNewCategory stores d's new category, when one is named, and points d at it. It runs under
// the write lock, before the reads that judge the rule.
func (s *Service) cashflowRuleApplyNewCategory(locked db.CashflowLockedConn, d *CashflowRuleDraft) error {
	if !d.NewCategorySet {
		return nil
	}
	if err := s.cashflowRuleStep(cashflowRuleStepCategory); err != nil {
		return err
	}
	stored, err := db.InsertNewCashflowOwnerCategory(locked, d.NewCategory, s.pluggyNow().UTC().Format(time.RFC3339))
	if err != nil {
		return cashflowRuleCategoryError(err)
	}
	if d.CategorySet && strings.TrimSpace(d.Category) != stored {
		return errRuleInvalid
	}
	d.Category, d.CategorySet = stored, true
	return nil
}

// applyCashflowRuleLocked holds the write lock. The category is stored first so the reads that follow see it;
// the new rule is judged before anything is written for the row, and the response is read last.
func (s *Service) applyCashflowRuleLocked(ctx context.Context, conn *sql.Conn, d CashflowRuleDraft) (models.CashflowRuleCreated, error) {
	locked := db.CashflowLockedConn{Ctx: ctx, Conn: conn}
	stamp := s.pluggyNow().UTC().Format(time.RFC3339)
	if err := s.cashflowRuleApplyNewCategory(locked, &d); err != nil {
		return models.CashflowRuleCreated{}, err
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
		Class: d.Class, Category: d.Category, MoveType: string(d.MoveType), Revision: db.CashflowNewRuleRevision,
		CreatedAt: stamp,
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
		Revision:    rule.Revision,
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
