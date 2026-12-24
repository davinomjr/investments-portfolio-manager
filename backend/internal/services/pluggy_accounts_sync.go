package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// maxPluggyAccountsPages stops a server that keeps reporting more pages from
// being followed forever. Accounts per item are few, so 100 is far above any real response.
const maxPluggyAccountsPages = 100

// errPluggyAccountsUpsert marks a failed accounts write, so callers can tell it from an API error with errors.Is.
// Never wrap the driver error: it can carry SQL detail and bound values.
var errPluggyAccountsUpsert = errors.New("accounts upsert failed")

// pluggyAccountPayload is the subset of a GET /accounts item that is stored.
// Numeric fields are pointers so an absent value binds NULL, not 0.
// Number and Owner are never decoded: they are personal data. TaxNumber is only used in memory.
type pluggyAccountPayload struct {
	ID            string                   `json:"id"`
	Type          string                   `json:"type"`
	Subtype       string                   `json:"subtype"`
	Name          string                   `json:"name"`
	MarketingName string                   `json:"marketingName"`
	CurrencyCode  string                   `json:"currencyCode"`
	Balance       *float64                 `json:"balance"`
	TaxNumber     string                   `json:"taxNumber"`
	CreditData    *pluggyAccountCreditData `json:"creditData"`
	UpdatedAt     string                   `json:"updatedAt"`
}

// pluggyAccountCreditData is the subset of a credit account's creditData the
// accounts sync stores. It is null for bank accounts; dates are stored as
// the strings Pluggy sends them.
type pluggyAccountCreditData struct {
	CreditLimit          *float64 `json:"creditLimit"`
	AvailableCreditLimit *float64 `json:"availableCreditLimit"`
	BalanceDueDate       string   `json:"balanceDueDate"`
	BalanceCloseDate     string   `json:"balanceCloseDate"`
	MinimumPayment       *float64 `json:"minimumPayment"`
}

// digitsOnlyCPF returns the digits of value when exactly 11 remain. Only digits
// and '.', '-', '/' and spaces are allowed; any other character, such as a mask
// '*', rejects the value even if 11 digits survive. CNPJs and other lengths are dropped.
func digitsOnlyCPF(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == '-' || r == '/' || r == ' ':
			// Accepted separator: contributes no digit.
		default:
			return "", false
		}
	}
	digits := b.String()
	if len(digits) != 11 {
		return "", false
	}
	return digits, true
}

// pluggyAccountRef identifies one account written by an item's accounts sync.
// ID keys the transactions and bills syncs; Type and Subtype are what the job
// detail reports, never the name.
// pluggyItemForeignAccountsSQL counts an item's stored accounts in a currency other than BRL.
const pluggyItemForeignAccountsSQL = `SELECT COUNT(*) FROM accounts WHERE item_id = ? AND currency NOT IN ` + cashflowReaisCurrenciesSQL

type pluggyAccountRef struct {
	ID      string
	Type    string
	Subtype string
}

// pluggyItemAccountsResult is what one healthy item's accounts sync did.
// Accounts is in Pluggy's order; SkippedNoID counts the id-less accounts not written.
type pluggyItemAccountsResult struct {
	OwnDocs     map[string]struct{}
	Accounts    []pluggyAccountRef
	SkippedNoID int
	// ForeignAccount is set when the item has an account in another currency, fetched or stored.
	// Its documents stay out of the own set, or its counterparties would turn BRL rows into own transfers.
	ForeignAccount bool
}

// syncPluggyAccountsForItem returns only the item's own document set, as before.
// Callers that need the accounts written use syncPluggyAccountsForItemDetailed.
func (s *Service) syncPluggyAccountsForItem(ctx context.Context, client *http.Client, apiKey, itemID, runAt string) (map[string]struct{}, error) {
	res, err := s.syncPluggyAccountsForItemDetailed(ctx, client, apiKey, itemID, runAt)
	if err != nil {
		return nil, err
	}
	return res.OwnDocs, nil
}

// syncPluggyAccountsForItemDetailed fetches every /accounts page of one healthy item and upserts them in one transaction.
// It returns the item's own CPFs (from bank taxNumbers), the accounts written and the id-less count.
// Any failure returns the zero result and writes nothing; errors never carry a body, URL or document.
func (s *Service) syncPluggyAccountsForItemDetailed(ctx context.Context, client *http.Client, apiKey, itemID, runAt string) (pluggyItemAccountsResult, error) {
	accounts := make([]pluggyAccountPayload, 0)
	for page := 1; ; page++ {
		if page > maxPluggyAccountsPages {
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: too many pages")
		}
		q := url.Values{}
		q.Set("itemId", itemID)
		q.Set("page", strconv.Itoa(page))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+"/accounts?"+q.Encode(), nil)
		if err != nil {
			// Never return the raw error: it contains the base URL (host).
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: build request failed")
		}
		req.Header.Set("X-API-KEY", apiKey)
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			// Never format the *url.Error: it carries the full URL. The
			// cause is either our own fixed text or the ctx error text.
			cause := "request failed"
			if ctxErr := ctx.Err(); ctxErr != nil {
				cause = ctxErr.Error()
			}
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: %s", cause)
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			// Endpoint + status code only: a body can carry personal data.
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: status %d", resp.StatusCode)
		}
		var out struct {
			Page       int                    `json:"page"`
			Total      int                    `json:"total"`
			TotalPages int                    `json:"totalPages"`
			Results    []pluggyAccountPayload `json:"results"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: invalid response")
		}
		accounts = append(accounts, out.Results...)
		if page >= out.TotalPages {
			break
		}
	}

	foreign := false
	for _, account := range accounts {
		if account.CurrencyCode != "" && account.CurrencyCode != defaultCurrency {
			foreign = true
		}
	}
	ownDocuments := make(map[string]struct{})
	for _, account := range accounts {
		if !strings.EqualFold(account.Type, "BANK") {
			continue
		}
		if digits, ok := digitsOnlyCPF(account.TaxNumber); ok {
			ownDocuments[digits] = struct{}{}
		}
	}
	// Clear raw tax numbers so a later debug print of these structs cannot show a CPF.
	for i := range accounts {
		accounts[i].TaxNumber = ""
	}

	if err := s.upsertPluggyAccounts(ctx, itemID, accounts, runAt); err != nil {
		return pluggyItemAccountsResult{}, err
	}
	var storedForeign int
	if err := s.DB.QueryRowContext(ctx, pluggyItemForeignAccountsSQL, itemID).Scan(&storedForeign); err != nil {
		return pluggyItemAccountsResult{}, fmt.Errorf("read item currencies: %w", err)
	}

	// The written accounts are the ones upsertPluggyAccounts keys: the same
	// blank-id rule decides what is skipped, so the counts match the rows.
	// An account id repeated across pages (or within one) is listed once,
	// at its first occurrence, so phase 2 syncs and counts it once. The
	// upsert above already keeps one row per id.
	result := pluggyItemAccountsResult{OwnDocs: ownDocuments, Accounts: make([]pluggyAccountRef, 0, len(accounts)), ForeignAccount: foreign || storedForeign > 0}
	seenAccounts := make(map[string]struct{}, len(accounts))
	for _, account := range accounts {
		if strings.TrimSpace(account.ID) == "" {
			result.SkippedNoID++
			continue
		}
		if _, dup := seenAccounts[account.ID]; dup {
			continue
		}
		seenAccounts[account.ID] = struct{}{}
		result.Accounts = append(result.Accounts, pluggyAccountRef{ID: account.ID, Type: account.Type, Subtype: account.Subtype})
	}
	return result, nil
}

// upsertPluggyAccounts writes one item's accounts in a single transaction.
// The conflict update must never touch history_complete_at: a full-history fetch sets it, and new rows start NULL.
// Accounts without an id are skipped, as upsertPluggyLots does: they would all collide on the empty id.
func (s *Service) upsertPluggyAccounts(ctx context.Context, itemID string, accounts []pluggyAccountPayload, runAt string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return errPluggyAccountsUpsert
	}
	defer tx.Rollback()
	for _, account := range accounts {
		if strings.TrimSpace(account.ID) == "" {
			continue
		}
		var creditLimit, availableCreditLimit, minimumPayment *float64
		balanceDueDate, balanceCloseDate := "", ""
		if account.CreditData != nil {
			creditLimit = account.CreditData.CreditLimit
			availableCreditLimit = account.CreditData.AvailableCreditLimit
			balanceDueDate = account.CreditData.BalanceDueDate
			balanceCloseDate = account.CreditData.BalanceCloseDate
			minimumPayment = account.CreditData.MinimumPayment
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO accounts(
				id, item_id, type, subtype, name, marketing_name, currency,
				balance, credit_limit, available_credit_limit,
				balance_due_date, balance_close_date, minimum_payment,
				updated_at, synced_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				item_id = excluded.item_id,
				type = excluded.type,
				subtype = excluded.subtype,
				name = excluded.name,
				marketing_name = excluded.marketing_name,
				currency = CASE WHEN excluded.currency = '' AND currency NOT IN ('', 'BRL') THEN currency ELSE excluded.currency END,
				balance = excluded.balance,
				credit_limit = excluded.credit_limit,
				available_credit_limit = excluded.available_credit_limit,
				balance_due_date = excluded.balance_due_date,
				balance_close_date = excluded.balance_close_date,
				minimum_payment = excluded.minimum_payment,
				updated_at = excluded.updated_at,
				synced_at = excluded.synced_at`,
			account.ID,
			itemID,
			account.Type,
			account.Subtype,
			account.Name,
			account.MarketingName,
			account.CurrencyCode,
			nullableFloat(account.Balance),
			nullableFloat(creditLimit),
			nullableFloat(availableCreditLimit),
			balanceDueDate,
			balanceCloseDate,
			nullableFloat(minimumPayment),
			account.UpdatedAt,
			runAt,
		); err != nil {
			// The sentinel only: never wrap the underlying driver error
			// or any bound value.
			return errPluggyAccountsUpsert
		}
	}
	if err := tx.Commit(); err != nil {
		return errPluggyAccountsUpsert
	}
	return nil
}

// pluggyIdentityOwnDocuments is the /identity fallback for an item's own CPF, used when no healthy bank account yielded one.
// A failure here is not a job failure: the caller ignores the error and keeps its own set. The error never carries a body, URL or document.
func (s *Service) pluggyIdentityOwnDocuments(ctx context.Context, client *http.Client, apiKey, itemID string) (map[string]struct{}, error) {
	q := url.Values{}
	q.Set("itemId", itemID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+"/identity?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("GET /identity: build request failed")
	}
	req.Header.Set("X-API-KEY", apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		cause := "request failed"
		if ctxErr := ctx.Err(); ctxErr != nil {
			cause = ctxErr.Error()
		}
		return nil, fmt.Errorf("GET /identity: %s", cause)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /identity: status %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Document string `json:"document"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("GET /identity: invalid response")
	}
	documents := make(map[string]struct{})
	if digits, ok := digitsOnlyCPF(out.Document); ok {
		documents[digits] = struct{}{}
	}
	return documents, nil
}
