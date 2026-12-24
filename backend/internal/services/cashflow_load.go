package services

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"investments-portfolio-manager/backend/internal/db"
)

// The IN list is the only part that varies, so it is filled in with placeholders at query time.
const (
	cashflowAccountsSQL = `SELECT a.id, a.name, a.type, a.subtype, a.currency, COALESCE(a.history_complete_at, ''), COALESCE(a.history_first_complete_at, ''),
		COALESCE(MIN(t.date), ''), COUNT(t.id), a.item_id
		FROM accounts a
		LEFT JOIN transactions t ON t.account_id = a.id
		WHERE a.item_id IN (%s)
		GROUP BY a.id
		ORDER BY a.id`
	cashflowTransactionsSQL = `SELECT t.id, t.account_id, a.type, a.item_id, t.date, t.description, t.type, t.status,
		t.pluggy_category_id, t.installment_number, t.total_installments, t.source_class, t.own_transfer, t.amount, t.amount_account_currency, t.currency, t.bill_id,
		o.transaction_id, o.category, o.month_offset, o.kind, o.reviewed, o.move_type
		FROM transactions t
		JOIN accounts a ON a.id = t.account_id
		LEFT JOIN transaction_overrides o ON o.transaction_id = t.id
		WHERE a.item_id IN (%s)
		ORDER BY t.date, t.id`
	cashflowClassMapSQL  = `SELECT pluggy_category_id, class, owner_category FROM cashflow_category_map`
	cashflowSeedNamesSQL = `SELECT name FROM cashflow_category_kinds`
)

// cashflowAccount summarises one in-scope account. Empty strings mean NULL or no transactions.
type cashflowAccount struct {
	ID, Name, Type, Subtype, HistoryCompleteAt, HistoryFirstCompleteAt, FirstDate string
	TxCount                                                                       int
	// Provider is set on an account of the active provider item. Its history never decides a month.
	Provider bool
}

// cashflowData is everything the classifier needs, read in one pass.
type cashflowData struct {
	Today    string // BRT YYYY-MM-DD
	Accounts []cashflowAccount
	// Stored currency of each in-scope account, keyed by id, as stored: empty means Pluggy sent none.
	AccountCurrency map[string]string
	// Configured items that are read: all of them except the held-out ones.
	InScopeItems []string
	// Configured items with an account in another currency. Their rows are in no figure.
	HeldOutItems []string
	// Accounts of the held-out items, for the warning count.
	HeldOutAccounts int
	// ProviderHeld is the provider item id when it is configured and listed: held out whole, even when all its accounts are reais.
	ProviderHeld string
	// ActiveItem is the provider item whose foreign accounts are read and converted. Empty means none.
	ActiveItem string
	// ProviderNotListed is set when the provider item is configured but not in the connected items: the feature is off.
	ProviderNotListed bool
	Inputs            []cashflowInput
	Classes           map[string]cashflowClassEntry
	Markers           []string
	// Provider markers, the same lists the ready gate reads.
	ProviderRSUMarkers, ProviderBrokerMarkers []string
	SeedCategories                            map[string]bool
	// Seed categories of kind income, copied into every classifier input.
	IncomeCategories   map[string]bool
	SpendingCategories map[string]bool
	Rules              []db.ResolvedCashflowRule
	// Stored rules the validator refused on this load. The summary warns about them.
	SkippedRules []db.SkippedCashflowRule
	// Every stored rule, highest position first, with its verdict. The rules page reads it.
	StoredRules []db.CashflowRuleStatus
}

type cashflowClassified struct {
	Input  cashflowInput
	Result cashflowResult
}

// loadCashflow reads the in-scope accounts and transactions. Scope is PluggyItemIDs,
// so an empty list yields no accounts and no inputs.
func (s *Service) loadCashflow(ctx context.Context) (cashflowData, error) {
	return s.loadCashflowOn(ctx, s.DB)
}

// cashflowRowsQuerier is *sql.DB, *sql.Conn or *sql.Tx. A rule save reads the whole state on its locked connection,
// because the pool holds one connection and a read through it would wait forever.
type cashflowRowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// loadCashflowOn is loadCashflow over q. It reads the provider state first, on q, and every later read of this
// load uses that one value.
func (s *Service) loadCashflowOn(ctx context.Context, q cashflowRowsQuerier) (cashflowData, error) {
	state, err := s.providerStateOn(ctx, q)
	if err != nil {
		return cashflowData{}, err
	}
	return s.loadCashflowWith(ctx, q, state)
}

// loadCashflowWith is loadCashflowOn with the provider state the caller read once for its request or write.
func (s *Service) loadCashflowWith(ctx context.Context, q cashflowRowsQuerier, state providerState) (cashflowData, error) {
	today := s.pluggyNow().In(snapshotLocation).Format(cashflowDayLayout)
	classes, err := loadCashflowClassesOn(ctx, q)
	if err != nil {
		return cashflowData{}, err
	}
	seed, err := loadCashflowSeedCategoriesOn(ctx, q)
	if err != nil {
		return cashflowData{}, err
	}
	spending, income, err := cashflowCategoryKindsOn(ctx, q)
	if err != nil {
		return cashflowData{}, err
	}
	statuses, err := db.LoadCashflowRuleStatuses(ctx, q)
	if err != nil {
		return cashflowData{}, fmt.Errorf("load cashflow rules: %w", err)
	}
	rules, skipped := db.SplitCashflowRules(statuses)
	data := cashflowData{Today: today, Classes: classes, Markers: s.Config.Cashflow.LiquidityMarkers, SeedCategories: seed, IncomeCategories: income, SpendingCategories: spending, Rules: rules, SkippedRules: skipped, StoredRules: statuses}
	data.ProviderHeld = state.Held
	data.ProviderNotListed = state.NotListed
	data.ActiveItem = state.Active
	data.ProviderRSUMarkers = s.Config.Cashflow.ProviderRSUMarkers
	data.ProviderBrokerMarkers = s.Config.Cashflow.ProviderBrokerMarkers

	items, err := loadCashflowScope(ctx, q, s.Config.PluggyItemIDs, &data)
	if err != nil {
		return cashflowData{}, err
	}
	if len(items) == 0 {
		return data, nil
	}
	placeholders, args := cashflowInScope(items)

	if data.Accounts, data.AccountCurrency, err = loadCashflowAccountsOn(ctx, q, placeholders, args, data.ActiveItem); err != nil {
		return cashflowData{}, err
	}
	if data.Inputs, err = loadCashflowInputsOn(ctx, q, placeholders, args, data); err != nil {
		return cashflowData{}, err
	}
	return data, nil
}

// cashflowScopeAccountsSQL reads the currency of every account of the configured items.
const cashflowScopeAccountsSQL = `SELECT item_id, currency FROM accounts WHERE item_id IN (%s)`

// cashflowReaisCurrenciesSQL is the stored currencies that read as reais: empty (Pluggy sent none) and BRL.
// Conservation keeps its own literal on purpose: it is an independent check.
const cashflowReaisCurrenciesSQL = "('', 'BRL')"

// loadCashflowScope is the one decision of which configured items are read. An item with any account
// whose stored currency is neither empty nor BRL is held out whole, so no figure can take its dollars
// for reais. The result keeps the configured order. A repeated configured id is read once. Lifting an item
// later also changes the conservation SQL (cashflow_totals.go) and the warning and in-use SQL.
func loadCashflowScope(ctx context.Context, q cashflowRowsQuerier, configured []string, data *cashflowData) ([]string, error) {
	if len(configured) == 0 {
		return nil, nil
	}
	placeholders, args := cashflowInScope(configured)
	rows, err := q.QueryContext(ctx, fmt.Sprintf(cashflowScopeAccountsSQL, placeholders), args...)
	if err != nil {
		return nil, fmt.Errorf("query cashflow scope: %w", err)
	}
	defer rows.Close()
	foreign := map[string]bool{}
	accounts := map[string]int{}
	for rows.Next() {
		var item, currency string
		if err := rows.Scan(&item, &currency); err != nil {
			return nil, fmt.Errorf("scan cashflow scope: %w", err)
		}
		accounts[item]++
		if currency != "" && currency != defaultCurrency {
			foreign[item] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cashflow scope: %w", err)
	}
	var inScope []string
	seen := map[string]bool{}
	for _, item := range configured {
		if seen[item] {
			continue
		}
		seen[item] = true
		if (foreign[item] && item != data.ActiveItem) || (data.ProviderHeld != "" && item == data.ProviderHeld) {
			data.HeldOutItems = append(data.HeldOutItems, item)
			data.HeldOutAccounts += accounts[item]
			continue
		}
		inScope = append(inScope, item)
	}
	data.InScopeItems = inScope
	return inScope, nil
}

func cashflowInScope(items []string) (string, []any) {
	args := make([]any, 0, len(items))
	for _, id := range items {
		args = append(args, id)
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(items)), ","), args
}

func (s *Service) loadCashflowClasses(ctx context.Context) (map[string]cashflowClassEntry, error) {
	return loadCashflowClassesOn(ctx, s.DB)
}

func loadCashflowClassesOn(ctx context.Context, q cashflowRowsQuerier) (map[string]cashflowClassEntry, error) {
	rows, err := q.QueryContext(ctx, cashflowClassMapSQL)
	if err != nil {
		return nil, fmt.Errorf("query cashflow category map: %w", err)
	}
	defer rows.Close()
	out := map[string]cashflowClassEntry{}
	for rows.Next() {
		var id string
		var entry cashflowClassEntry
		if err := rows.Scan(&id, &entry.Class, &entry.Category); err != nil {
			return nil, fmt.Errorf("scan cashflow category map: %w", err)
		}
		out[id] = entry
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cashflow category map: %w", err)
	}
	return out, nil
}

func loadCashflowSeedCategoriesOn(ctx context.Context, q cashflowRowsQuerier) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, cashflowSeedNamesSQL)
	if err != nil {
		return nil, fmt.Errorf("query cashflow categories: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan cashflow category: %w", err)
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cashflow categories: %w", err)
	}
	return out, nil
}

// loadCashflowAccountsOn returns the accounts and, keyed by id, their stored currency as stored (empty stays empty).
func loadCashflowAccountsOn(ctx context.Context, q cashflowRowsQuerier, placeholders string, args []any, activeItem string) ([]cashflowAccount, map[string]string, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(cashflowAccountsSQL, placeholders), args...)
	if err != nil {
		return nil, nil, fmt.Errorf("query cashflow accounts: %w", err)
	}
	defer rows.Close()
	var out []cashflowAccount
	currency := map[string]string{}
	for rows.Next() {
		var (
			a       cashflowAccount
			curCode string
			item    string
		)
		if err := rows.Scan(&a.ID, &a.Name, &a.Type, &a.Subtype, &curCode, &a.HistoryCompleteAt, &a.HistoryFirstCompleteAt, &a.FirstDate, &a.TxCount, &item); err != nil {
			return nil, nil, fmt.Errorf("scan cashflow account: %w", err)
		}
		a.Provider = activeItem != "" && item == activeItem
		currency[a.ID] = curCode
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate cashflow accounts: %w", err)
	}
	return out, currency, nil
}

func loadCashflowInputsOn(ctx context.Context, q cashflowRowsQuerier, placeholders string, args []any, data cashflowData) ([]cashflowInput, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(cashflowTransactionsSQL, placeholders), args...)
	if err != nil {
		return nil, fmt.Errorf("query cashflow transactions: %w", err)
	}
	defer rows.Close()
	var out []cashflowInput
	for rows.Next() {
		var (
			r                        cashflowRow
			accountType, itemID      string
			ownTransfer              int
			amountAccount            sql.NullFloat64
			overrideID               sql.NullString
			category, kind, moveType sql.NullString
			monthOffset, rvwd        sql.NullInt64
			installment, total       sql.NullInt64
		)
		if err := rows.Scan(&r.ID, &r.AccountID, &accountType, &itemID, &r.Date, &r.Description, &r.Type, &r.Status,
			&r.PluggyCategoryID, &installment, &total, &r.SourceClass, &ownTransfer, &r.Amount, &amountAccount, &r.Currency, &r.BillID,
			&overrideID, &category, &monthOffset, &kind, &rvwd, &moveType); err != nil {
			return nil, fmt.Errorf("scan cashflow transaction: %w", err)
		}
		if installment.Valid {
			v := int(installment.Int64)
			r.InstallmentNumber = &v
		}
		if total.Valid {
			v := int(total.Int64)
			r.TotalInstallments = &v
		}
		r.OwnTransfer = ownTransfer != 0
		r.ActiveForeign = data.ActiveItem != "" && itemID == data.ActiveItem && data.AccountCurrency[r.AccountID] != defaultCurrency
		if amountAccount.Valid {
			v := amountAccount.Float64
			r.AmountAccountCurrency = &v
		}
		var override *cashflowOverride
		if overrideID.Valid {
			override = &cashflowOverride{Category: category.String}
			if monthOffset.Valid {
				m := int(monthOffset.Int64)
				override.MonthOffset = &m
			}
			if kind.Valid {
				k := kind.String
				override.Kind = &k
			}
			if kind.String == kindMove && moveType.Valid {
				override.MoveType = moveType.String
			}
			if rvwd.Valid {
				b := rvwd.Int64 != 0
				override.Reviewed = &b
			}
		}
		out = append(out, cashflowInput{
			Row:             r,
			AccountType:     accountType,
			AccountCurrency: data.AccountCurrency[r.AccountID],
			Override:        override,
			Classes:         data.Classes,
			Markers:         data.Markers,
			ProviderActive:  data.ActiveItem != "",
			Provider:        data.ActiveItem != "" && itemID == data.ActiveItem,
			ProviderRSU:     data.ProviderRSUMarkers,
			ProviderBroker:  data.ProviderBrokerMarkers,
			Today:           data.Today,
			Rules:           data.Rules,
			// Seed kinds for the rule override fit check.
			SpendingCategories: data.SpendingCategories,
			IncomeCategories:   data.IncomeCategories,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cashflow transactions: %w", err)
	}
	// The cursor is closed before the rate lookups: a pooled connection runs one query at a time.
	rows.Close()
	for i := range out {
		if data.ActiveItem == "" || !cashflowIsDollarOfForeignAccount(out[i].AccountCurrency, out[i].Row) {
			continue
		}
		conv, err := cashflowConvertDollarRow(ctx, q, out[i].Row)
		if err != nil {
			return nil, fmt.Errorf("convert cashflow dollar row: %w", err)
		}
		out[i].Row.Conversion = &conv
	}
	return out, nil
}

// cashflowIsDollarOfForeignAccount is a dollar row in an account that is not in reais. Only the active provider
// item has such accounts in scope, so these rows are its dollar rows.
func cashflowIsDollarOfForeignAccount(accountCurrency string, row cashflowRow) bool {
	return currencyOrDefault(accountCurrency) != defaultCurrency && currencyOrDefault(row.Currency) == fxDollarCurrency
}

// classifyAll runs the pure classifier over every input, keeping the input order.
// The loader's SQL sets that order (date, then id).
func (d cashflowData) classifyAll() []cashflowClassified {
	out := make([]cashflowClassified, 0, len(d.Inputs))
	for _, in := range d.Inputs {
		out = append(out, cashflowClassified{Input: in, Result: classifyCashflow(d.effectiveInput(in))})
	}
	return out
}

// effectiveInput drops an override category that left the seed, so the row falls back to
// its mapped category. The stored input is kept as loaded: the queue still sees the stored
// category. An empty seed (hand-built data, or a database with no seed rows) means no seed
// check, so nothing changes; without this an empty table would drop every override.
func (d cashflowData) effectiveInput(in cashflowInput) cashflowInput {
	in.IncomeCategories = d.IncomeCategories
	in.SpendingCategories = d.SpendingCategories
	if len(d.SeedCategories) == 0 || in.Override == nil || in.Override.Category == "" || d.SeedCategories[in.Override.Category] {
		return in
	}
	o := *in.Override
	o.Category = ""
	in.Override = &o
	return in
}
