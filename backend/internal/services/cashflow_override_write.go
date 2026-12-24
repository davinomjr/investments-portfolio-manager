package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// ErrCashflowTransactionNotFound is returned when the id is not an in-scope transaction.
var ErrCashflowTransactionNotFound = errors.New("transaction not found")

// errOverrideBody never names the offending field or value, so a bad body cannot leak data.
const errOverrideBody cashflowOverrideError = "invalid override"

// Fixed reasons for a row with no amount in reais. They say why, never the amount or the currency.
const (
	errOverrideNoAmount       cashflowOverrideError = "this row has no amount in reais, so it cannot take a kind or move type"
	errOverrideNoAmountReview cashflowOverrideError = "a dollar row without an amount in reais cannot be marked reviewed"
)

// CashflowOverridePatch is the request-side patch, exported so the HTTP layer can hold it.
type CashflowOverridePatch = cashflowOverridePatch

const (
	cashflowFieldCategory    = "category"
	cashflowFieldNewCategory = "new_category"
	cashflowFieldMonthOffset = "month_offset"
	cashflowFieldKind        = "kind"
	cashflowFieldReviewed    = "reviewed"
	cashflowFieldMoveType    = "move_type"

	// The stored flag is 1 or NULL: un-reviewing removes the row's mark rather than storing 0.
	cashflowReviewedStored = 1

	cashflowBeginImmediateSQL = `BEGIN IMMEDIATE`
	cashflowCommitSQL         = `COMMIT`
	cashflowCategoryKindsSQL  = `SELECT name, kind FROM cashflow_category_kinds`
	cashflowOverrideReadSQL   = `SELECT category, month_offset, kind, reviewed, move_type FROM transaction_overrides WHERE transaction_id = ?`
	cashflowOverrideDeleteSQL = `DELETE FROM transaction_overrides WHERE transaction_id = ?`
	// move_type is NULL unless the stored kind is move, so a write of any other kind cannot leave a type behind.
	cashflowOverrideUpsertSQL = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed, move_type)
		VALUES(?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(transaction_id) DO UPDATE SET category = excluded.category, updated_at = excluded.updated_at,
		month_offset = excluded.month_offset, kind = excluded.kind, reviewed = excluded.reviewed,
		move_type = CASE WHEN excluded.kind = 'move' THEN excluded.move_type ELSE NULL END`
)

// CashflowOverrideRejection reports whether err is a client mistake in the patch, and its fixed
// text. Any other error is a server failure.
func CashflowOverrideRejection(err error) (detail string, ok bool) {
	var rejection cashflowOverrideError
	if errors.As(err, &rejection) {
		return rejection.Error(), true
	}
	return "", false
}

// ParseCashflowOverridePatch decodes a request body as one JSON object. An absent key is not
// set, a JSON null clears the field, and a wrong type, an unknown key, a repeated key or any
// trailing data is an error.
func ParseCashflowOverridePatch(body []byte) (CashflowOverridePatch, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return CashflowOverridePatch{}, errOverrideBody
	}
	var p CashflowOverridePatch
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		key, isKey := tok.(string)
		if err != nil || !isKey || seen[key] {
			return CashflowOverridePatch{}, errOverrideBody
		}
		seen[key] = true
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return CashflowOverridePatch{}, errOverrideBody
		}
		if err := cashflowSetPatchField(&p, key, raw); err != nil {
			return CashflowOverridePatch{}, errOverrideBody
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return CashflowOverridePatch{}, errOverrideBody
	}
	if _, err := dec.Token(); err != io.EOF {
		return CashflowOverridePatch{}, errOverrideBody
	}
	return p, nil
}

func cashflowSetPatchField(p *CashflowOverridePatch, key string, raw json.RawMessage) error {
	var err error
	switch key {
	case cashflowFieldCategory:
		p.Category, err = cashflowParsePatchField[string](raw)
	case cashflowFieldNewCategory:
		p.NewCategory, err = cashflowParsePatchField[string](raw)
	case cashflowFieldMonthOffset:
		p.MonthOffset, err = cashflowParsePatchField[int](raw)
	case cashflowFieldKind:
		p.Kind, err = cashflowParsePatchField[string](raw)
	case cashflowFieldReviewed:
		p.Reviewed, err = cashflowParsePatchField[bool](raw)
	case cashflowFieldMoveType:
		p.MoveType, err = cashflowParsePatchField[config.RuleMoveType](raw)
	default:
		return errOverrideBody
	}
	return err
}

func cashflowParsePatchField[T any](raw json.RawMessage) (cashflowPatch[T], error) {
	if string(raw) == "null" {
		return cashflowPatch[T]{Set: true, Null: true}, nil
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return cashflowPatch[T]{}, errOverrideBody
	}
	return cashflowPatch[T]{Set: true, Value: v}, nil
}

// PatchCashflowOverride validates the patch against the row, stores the result in one SQL
// transaction and returns the row as the classifier now sees it. A rejected patch writes nothing.
func (s *Service) PatchCashflowOverride(ctx context.Context, id string, p CashflowOverridePatch) (models.CashflowTransaction, error) {
	return s.patchCashflowOverride(ctx, id, p, nil)
}

// patchCashflowOverride reads the row only under the write lock, so the decision never rests on state
// read before a concurrent write. beforeLock runs between the request and the lock; tests use it to
// land a concurrent write there.
func (s *Service) patchCashflowOverride(ctx context.Context, id string, p CashflowOverridePatch, beforeLock func()) (models.CashflowTransaction, error) {
	// An empty patch is a read: it must not touch updated_at or the stored row.
	if cashflowPatchEmpty(p) {
		data, err := s.loadCashflow(ctx)
		if err != nil {
			return models.CashflowTransaction{}, err
		}
		in, ok := cashflowFindInput(data, id)
		if !ok {
			return models.CashflowTransaction{}, ErrCashflowTransactionNotFound
		}
		return cashflowTransactionView(cashflowClassified{Input: in, Result: classifyCashflow(data.effectiveInput(in))}, cashflowAccountNames(data)[in.Row.AccountID]), nil
	}
	if beforeLock != nil {
		beforeLock()
	}
	return s.writeCashflowOverrideTx(ctx, id, p)
}

func cashflowPatchEmpty(p CashflowOverridePatch) bool {
	return !p.Category.Set && !p.NewCategory.Set && !p.MonthOffset.Set && !p.Kind.Set && !p.Reviewed.Set && !p.MoveType.Set
}

// writeCashflowOverrideTx takes the write lock first, then reads the row, its stored override and every
// category kind inside the lock, so a patch always starts from the state the database holds at that moment.
// The response row is read inside the lock, before the commit, so nothing reads after a committed write.
func (s *Service) writeCashflowOverrideTx(ctx context.Context, id string, p CashflowOverridePatch) (models.CashflowTransaction, error) {
	return runCashflowLockedWrite(s, ctx, func(lockCtx context.Context, conn *sql.Conn) (models.CashflowTransaction, error) {
		return s.applyCashflowOverrideLocked(lockCtx, conn, id, p)
	})
}

// runCashflowLockedWrite runs apply under the write lock on one connection and commits when it returns no
// error. Everything under the lock gets a context that ignores the request's cancellation, because a client
// that disconnects mid-transaction would otherwise leave the lock held by an interrupted transaction. The
// context is derived before the closure runs, so apply never sees the request's context.
func runCashflowLockedWrite[T any](s *Service, ctx context.Context, apply func(lockCtx context.Context, conn *sql.Conn) (T, error)) (T, error) {
	var zero T
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return zero, fmt.Errorf("open write connection: %w", err)
	}
	defer func() { _ = conn.Close() }()

	lockCtx := context.WithoutCancel(ctx)
	// BEGIN IMMEDIATE takes the write lock before the first read, so a concurrent writer waits out busy_timeout.
	if _, err := conn.ExecContext(lockCtx, cashflowBeginImmediateSQL); err != nil {
		return zero, fmt.Errorf("begin write: %w", err)
	}
	// Unless the commit succeeded, the transaction is rolled back, also on a panic. A connection returned
	// to the pool inside an open transaction would take later writes into it, and they would be lost.
	committed := false
	defer func() {
		if !committed {
			rollbackCashflowOverride(conn)
		}
	}()
	out, err := apply(lockCtx, conn)
	if err != nil {
		return zero, err
	}
	if _, err := conn.ExecContext(lockCtx, cashflowCommitSQL); err != nil {
		return zero, fmt.Errorf("commit write: %w", err)
	}
	committed = true
	return out, nil
}

// applyCashflowOverrideLocked runs inside the BEGIN IMMEDIATE transaction opened by the caller. The row
// is read here, and a new category is stored before the kinds are read, so the decision sees it.
func (s *Service) applyCashflowOverrideLocked(ctx context.Context, conn *sql.Conn, id string, p CashflowOverridePatch) (models.CashflowTransaction, error) {
	data, err := s.loadCashflowOn(ctx, conn)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	in, ok := cashflowFindInput(data, id)
	if !ok {
		return models.CashflowTransaction{}, ErrCashflowTransactionNotFound
	}
	if err := cashflowRefuseNoAmountPatch(in, p); err != nil {
		return models.CashflowTransaction{}, err
	}
	stamp := s.pluggyNow().UTC().Format(time.RFC3339)
	p, err = s.cashflowPatchNewCategoryLocked(db.CashflowLockedConn{Ctx: ctx, Conn: conn}, p, stamp)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	cur, err := readCashflowOverride(ctx, conn, id)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	ovCtx, err := cashflowOverrideContextLocked(ctx, conn, in, cur, p)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	next, remove, err := cashflowResolveOverride(cur, p, ovCtx)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	if err := s.cashflowRuleStep(cashflowRuleStepOverride); err != nil {
		return models.CashflowTransaction{}, err
	}
	if err := writeCashflowOverrideLocked(ctx, conn, id, next, remove, stamp); err != nil {
		return models.CashflowTransaction{}, err
	}
	return s.cashflowTransactionOn(ctx, conn, id)
}

// cashflowRefuseNoAmountPatch refuses a kind or move type on a row with no amount in reais, and marking
// a dollar row reviewed, which stays queued until it has an amount. Clearing a field is always allowed.
func cashflowRefuseNoAmountPatch(in cashflowInput, p cashflowOverridePatch) error {
	if _, noAmount := cashflowNoAmountResult(in); !noAmount {
		return nil
	}
	if (p.Kind.Set && !p.Kind.Null) || (p.MoveType.Set && !p.MoveType.Null) {
		return errOverrideNoAmount
	}
	if p.Reviewed.Set && !p.Reviewed.Null && p.Reviewed.Value && cashflowDollarInBRLAccount(in) {
		return errOverrideNoAmountReview
	}
	return nil
}

// cashflowHasNoAmount reports a row with no amount in reais.
func cashflowHasNoAmount(in cashflowInput) bool {
	_, noAmount := cashflowNoAmountResult(in)
	return noAmount
}

// cashflowDollarInBRLAccount is a dollar row of a BRL account: its amount is missing, and it cannot be reviewed.
func cashflowDollarInBRLAccount(in cashflowInput) bool {
	return currencyOrDefault(in.AccountCurrency) == defaultCurrency && in.Row.Currency == "USD"
}

// cashflowPatchNewCategoryLocked stores the patch's new category and returns the patch naming it as its
// category, so the rest of the decision judges one category. The name is refused when it is taken or
// invalid, and a category field that names another name is refused too.
func (s *Service) cashflowPatchNewCategoryLocked(locked db.CashflowLockedConn, p CashflowOverridePatch, stamp string) (CashflowOverridePatch, error) {
	if !p.NewCategory.Set {
		return p, nil
	}
	if p.NewCategory.Null {
		return p, errOverrideBody
	}
	if err := s.cashflowRuleStep(cashflowRuleStepCategory); err != nil {
		return p, err
	}
	stored, err := db.InsertNewCashflowOwnerCategory(locked, p.NewCategory.Value, stamp)
	if err != nil {
		return p, cashflowRuleCategoryError(err)
	}
	if p.Category.Set && (p.Category.Null || strings.TrimSpace(p.Category.Value) != stored) {
		return p, errOverrideBody
	}
	p.Category = cashflowPatch[string]{Set: true, Value: stored}
	p.NewCategory = cashflowPatch[string]{}
	return p, nil
}

// rollbackCashflowOverride uses a background context so a cancelled caller cannot leave the write lock held.
func rollbackCashflowOverride(conn *sql.Conn) {
	_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
}

// readCashflowOverride returns the stored override of one row, or the zero state when it has none.
func readCashflowOverride(ctx context.Context, conn *sql.Conn, id string) (cashflowOverrideState, error) {
	var (
		category string
		month    sql.NullInt64
		kind     sql.NullString
		reviewed sql.NullInt64
		moveType sql.NullString
	)
	err := conn.QueryRowContext(ctx, cashflowOverrideReadSQL, id).Scan(&category, &month, &kind, &reviewed, &moveType)
	if errors.Is(err, sql.ErrNoRows) {
		return cashflowOverrideState{}, nil
	}
	if err != nil {
		return cashflowOverrideState{}, fmt.Errorf("read override: %w", err)
	}
	st := cashflowOverrideState{Category: category}
	if month.Valid {
		v := int(month.Int64)
		st.MonthOffset = &v
	}
	if kind.Valid {
		k := kind.String
		st.Kind = &k
	}
	if reviewed.Valid {
		b := reviewed.Int64 != 0
		st.Reviewed = &b
	}
	// Read the type only under a stored move kind, as the loader does, so a stale type never comes back.
	if kind.Valid && kind.String == kindMove && moveType.Valid {
		st.MoveType = config.RuleMoveType(moveType.String)
	}
	return st, nil
}

func writeCashflowOverrideLocked(ctx context.Context, conn *sql.Conn, id string, st cashflowOverrideState, remove bool, stamp string) error {
	if remove {
		if _, err := conn.ExecContext(ctx, cashflowOverrideDeleteSQL, id); err != nil {
			return fmt.Errorf("delete override: %w", err)
		}
		return nil
	}
	var month, kind, reviewed any
	if st.MonthOffset != nil {
		month = *st.MonthOffset
	}
	if st.Kind != nil {
		kind = *st.Kind
	}
	if st.Reviewed != nil && *st.Reviewed {
		reviewed = cashflowReviewedStored
	}
	var moveType any
	if st.Kind != nil && *st.Kind == kindMove && st.MoveType != "" {
		moveType = string(st.MoveType)
	}
	if _, err := conn.ExecContext(ctx, cashflowOverrideUpsertSQL, id, st.Category, stamp, month, kind, reviewed, moveType); err != nil {
		return fmt.Errorf("upsert override: %w", err)
	}
	return nil
}

func cashflowFindInput(data cashflowData, id string) (cashflowInput, bool) {
	for _, in := range data.Inputs {
		if in.Row.ID == id {
			return in, true
		}
	}
	return cashflowInput{}, false
}

// cashflowOverrideContextLocked builds what validation needs for one row, inside the write lock.
// The row is classified as stored, so a concurrent write is seen. A merged override that leaves a
// kind or an existing category is judged without rules; one that leaves neither is judged with
// the rules as built. The natural kind drops the owner's kind and the committed hold-out.
func cashflowOverrideContextLocked(ctx context.Context, q cashflowCategoryKindsQuerier, in cashflowInput, cur cashflowOverrideState, p CashflowOverridePatch) (cashflowOverrideContext, error) {
	spending, income, err := cashflowCategoryKindsOn(ctx, q)
	if err != nil {
		return cashflowOverrideContext{}, err
	}
	in.Override = cashflowStoredOverride(cur)
	in.SpendingCategories, in.IncomeCategories = spending, income
	// Probed as posted, like the natural kind: a future pending row becomes a posted row once it posts.
	cleared := in
	cleared.Override = nil
	cleared.Row.Status = txStatusPosted
	_, ruleDecides := cashflowRuleFor(cleared)
	withRules := !cashflowPatchLeavesManual(cur, p, spending, income)
	if !withRules {
		in.Rules = nil
	}
	return cashflowOverrideContext{
		NaturalKind:        cashflowNaturalKindWith(in, withRules),
		MappedCategory:     cashflowMappedCategoryWith(in, withRules),
		KindCategory:       cashflowSeedCategory(in),
		RuleDecides:        ruleDecides,
		NoAmount:           cashflowHasNoAmount(in),
		SpendingCategories: spending,
		IncomeCategories:   income,
		MoveTypes:          cashflowMoveTypesFor(in.AccountType, in.Row.Type),
		CardPurchase:       cashflowCardPurchase(in.AccountType, in.Row.Type),
	}, nil
}

// cashflowPatchLeavesManual reports whether the merged override keeps a kind, or a category that exists.
func cashflowPatchLeavesManual(cur cashflowOverrideState, p CashflowOverridePatch, spending, income map[string]bool) bool {
	kind := cur.Kind
	if p.Kind.Set {
		kind = nil
		if !p.Kind.Null {
			k := p.Kind.Value
			kind = &k
		}
	}
	category := cur.Category
	if p.Category.Set {
		category = ""
		if !p.Category.Null {
			category = p.Category.Value
		}
	}
	return kind != nil || spending[category] || income[category]
}

// cashflowStoredOverride is the override a stored state gives the row, or nil when it has none.
func cashflowStoredOverride(cur cashflowOverrideState) *cashflowOverride {
	if cur.Category == "" && cur.MonthOffset == nil && cur.Kind == nil && cur.Reviewed == nil {
		return nil
	}
	return &cashflowOverride{Category: cur.Category, MonthOffset: cur.MonthOffset, Kind: cur.Kind, Reviewed: cur.Reviewed, MoveType: string(cur.MoveType)}
}

// cashflowNaturalKind is the row's kind without rules, without the owner's kind override and
// without the committed hold-out. Responses use it, so the form offers only what the API accepts.
func cashflowNaturalKind(in cashflowInput) string {
	return cashflowNaturalKindWith(in, false)
}

func cashflowNaturalKindWith(in cashflowInput, withRules bool) string {
	probe := cashflowNaturalProbe(in, withRules)
	switch classifyCashflow(probe).Bucket {
	case bucketSpending:
		return kindSpending
	case bucketIncome:
		return kindIncome
	case bucketMove:
		return kindMove
	case bucketInvestmentIncome:
		return kindInvestmentIncome
	default:
		return ""
	}
}

// cashflowMappedCategory is the owner category the classifier gives the row without its kind:
// the rule's when a rule decides it, else the seed's. Only spending and income classes map.
func cashflowMappedCategory(in cashflowInput) string {
	return cashflowMappedCategoryWith(in, true)
}

func cashflowMappedCategoryWith(in cashflowInput, withRules bool) string {
	probe := cashflowNaturalProbe(in, withRules)
	if rule, ok := cashflowRuleFor(probe); ok {
		return cashflowClassCategory(cashflowRuledEntry(probe, rule))
	}
	return cashflowSeedCategory(in)
}

// cashflowNaturalProbe is the row as the natural kind sees it: posted, with the kind override
// removed, and with the rules only when withRules is set.
func cashflowNaturalProbe(in cashflowInput, withRules bool) cashflowInput {
	probe := in
	probe.Row.Status = txStatusPosted
	if in.Override != nil && in.Override.Kind != nil {
		o := *in.Override
		o.Kind = nil
		probe.Override = &o
	}
	if !withRules {
		probe.Rules = nil
	}
	return probe
}

// cashflowSeedCategory is the seed's owner category for the row's Pluggy category, without rules.
func cashflowSeedCategory(in cashflowInput) string {
	entry, ok := in.Classes[in.Row.PluggyCategoryID]
	if !ok {
		return ""
	}
	return cashflowClassCategory(entry)
}

func cashflowClassCategory(entry cashflowClassEntry) string {
	if entry.Class != classSpending && entry.Class != classIncome {
		return ""
	}
	return entry.Category
}

// cashflowCategoryKindsQuerier is *sql.DB or *sql.Conn. Inside the write lock the category kinds
// must be read on the locked connection: the pool may hold a single connection.
type cashflowCategoryKindsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func (s *Service) loadCashflowCategoryKinds(ctx context.Context) (spending, income map[string]bool, err error) {
	return cashflowCategoryKindsOn(ctx, s.DB)
}

func cashflowCategoryKindsOn(ctx context.Context, q cashflowCategoryKindsQuerier) (spending, income map[string]bool, err error) {
	rows, err := q.QueryContext(ctx, cashflowCategoryKindsSQL)
	if err != nil {
		return nil, nil, fmt.Errorf("query cashflow category kinds: %w", err)
	}
	defer rows.Close()
	spending, income = map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			return nil, nil, fmt.Errorf("scan cashflow category kind: %w", err)
		}
		switch kind {
		case kindSpending:
			spending[name] = true
		case kindIncome:
			income[name] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate cashflow category kinds: %w", err)
	}
	return spending, income, nil
}

// cashflowTransactionByID returns the row as the classifier now sees it.
func (s *Service) cashflowTransactionByID(ctx context.Context, id string) (models.CashflowTransaction, error) {
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	return cashflowTransactionFromData(data, id)
}

// cashflowTransactionOn returns the row as the classifier now sees it, read on the locked connection.
func (s *Service) cashflowTransactionOn(ctx context.Context, conn *sql.Conn, id string) (models.CashflowTransaction, error) {
	data, err := s.loadCashflowOn(ctx, conn)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	return cashflowTransactionFromData(data, id)
}

func cashflowTransactionFromData(data cashflowData, id string) (models.CashflowTransaction, error) {
	in, ok := cashflowFindInput(data, id)
	if !ok {
		return models.CashflowTransaction{}, ErrCashflowTransactionNotFound
	}
	classified := cashflowClassified{Input: in, Result: classifyCashflow(data.effectiveInput(in))}
	return cashflowTransactionView(classified, cashflowAccountNames(data)[in.Row.AccountID]), nil
}
