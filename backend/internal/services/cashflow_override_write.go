package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// ErrCashflowTransactionNotFound is returned when the id is not an in-scope transaction.
var ErrCashflowTransactionNotFound = errors.New("transaction not found")

// errOverrideBody never names the offending field or value, so a bad body cannot leak data.
const errOverrideBody cashflowOverrideError = "invalid override"

// CashflowOverridePatch is the request-side patch, exported so the HTTP layer can hold it.
type CashflowOverridePatch = cashflowOverridePatch

const (
	cashflowFieldCategory    = "category"
	cashflowFieldMonthOffset = "month_offset"
	cashflowFieldKind        = "kind"
	cashflowFieldReviewed    = "reviewed"

	// The stored flag is 1 or NULL: un-reviewing removes the row's mark rather than storing 0.
	cashflowReviewedStored = 1

	cashflowCategoryKindsSQL  = `SELECT name, kind FROM cashflow_categories`
	cashflowOverrideDeleteSQL = `DELETE FROM transaction_overrides WHERE transaction_id = ?`
	cashflowOverrideUpsertSQL = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed)
		VALUES(?, ?, ?, ?, ?, ?)
		ON CONFLICT(transaction_id) DO UPDATE SET category = excluded.category, updated_at = excluded.updated_at,
		month_offset = excluded.month_offset, kind = excluded.kind, reviewed = excluded.reviewed`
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

// ParseCashflowOverridePatch decodes a request body. An absent key is not set, a JSON null
// clears the field, and any other type or unknown key is an error.
func ParseCashflowOverridePatch(body []byte) (CashflowOverridePatch, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return CashflowOverridePatch{}, errOverrideBody
	}
	var p CashflowOverridePatch
	var err error
	for key, raw := range fields {
		switch key {
		case cashflowFieldCategory:
			p.Category, err = cashflowParsePatchField[string](raw)
		case cashflowFieldMonthOffset:
			p.MonthOffset, err = cashflowParsePatchField[int](raw)
		case cashflowFieldKind:
			p.Kind, err = cashflowParsePatchField[string](raw)
		case cashflowFieldReviewed:
			p.Reviewed, err = cashflowParsePatchField[bool](raw)
		default:
			return CashflowOverridePatch{}, errOverrideBody
		}
		if err != nil {
			return CashflowOverridePatch{}, errOverrideBody
		}
	}
	return p, nil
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
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	in, ok := cashflowFindInput(data, id)
	if !ok {
		return models.CashflowTransaction{}, ErrCashflowTransactionNotFound
	}
	ovCtx, err := s.cashflowOverrideContextFor(ctx, in)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	next, remove, err := cashflowResolveOverride(cashflowStateOf(in.Override), p, ovCtx)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	if err := s.writeCashflowOverride(ctx, id, next, remove); err != nil {
		return models.CashflowTransaction{}, err
	}
	return s.cashflowTransactionByID(ctx, id)
}

func cashflowFindInput(data cashflowData, id string) (cashflowInput, bool) {
	for _, in := range data.Inputs {
		if in.Row.ID == id {
			return in, true
		}
	}
	return cashflowInput{}, false
}

// cashflowOverrideContextFor builds what validation needs for one row. The natural kind is
// classified without the owner's kind and without the committed hold-out, so a fix that
// would only apply under those is judged against the row's real bucket.
func (s *Service) cashflowOverrideContextFor(ctx context.Context, in cashflowInput) (cashflowOverrideContext, error) {
	spending, income, err := s.loadCashflowCategoryKinds(ctx)
	if err != nil {
		return cashflowOverrideContext{}, err
	}
	return cashflowOverrideContext{
		NaturalKind:        cashflowNaturalKind(in),
		MappedCategory:     cashflowMappedCategory(in),
		SpendingCategories: spending,
		IncomeCategories:   income,
	}, nil
}

func cashflowNaturalKind(in cashflowInput) string {
	probe := in
	probe.Row.Status = txStatusPosted
	if in.Override != nil {
		o := *in.Override
		o.Kind = nil
		probe.Override = &o
	}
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

// cashflowMappedCategory is the owner category the seed gives this row's Pluggy category,
// only for spending and income classes.
func cashflowMappedCategory(in cashflowInput) string {
	entry, ok := in.Classes[in.Row.PluggyCategoryID]
	if !ok || (entry.Class != classSpending && entry.Class != classIncome) {
		return ""
	}
	return entry.Category
}

func (s *Service) loadCashflowCategoryKinds(ctx context.Context) (spending, income map[string]bool, err error) {
	rows, err := s.DB.QueryContext(ctx, cashflowCategoryKindsSQL)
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

func cashflowStateOf(o *cashflowOverride) cashflowOverrideState {
	if o == nil {
		return cashflowOverrideState{}
	}
	return cashflowOverrideState{
		Category:    o.Category,
		MonthOffset: copyPtr(o.MonthOffset),
		Kind:        copyPtr(o.Kind),
		Reviewed:    copyPtr(o.Reviewed),
	}
}

func (s *Service) writeCashflowOverride(ctx context.Context, id string, st cashflowOverrideState, remove bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin override write: %w", err)
	}
	defer tx.Rollback()

	if remove {
		if _, err := tx.ExecContext(ctx, cashflowOverrideDeleteSQL, id); err != nil {
			return fmt.Errorf("delete override: %w", err)
		}
	} else {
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
		stamp := s.pluggyNow().UTC().Format(time.RFC3339)
		if _, err := tx.ExecContext(ctx, cashflowOverrideUpsertSQL, id, st.Category, stamp, month, kind, reviewed); err != nil {
			return fmt.Errorf("upsert override: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit override write: %w", err)
	}
	return nil
}

func (s *Service) cashflowTransactionByID(ctx context.Context, id string) (models.CashflowTransaction, error) {
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowTransaction{}, err
	}
	in, ok := cashflowFindInput(data, id)
	if !ok {
		return models.CashflowTransaction{}, ErrCashflowTransactionNotFound
	}
	classified := cashflowClassified{Input: in, Result: classifyCashflow(in)}
	return cashflowTransactionView(classified, cashflowAccountNames(data)[in.Row.AccountID]), nil
}
