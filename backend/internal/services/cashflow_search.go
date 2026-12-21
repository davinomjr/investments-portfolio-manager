package services

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"investments-portfolio-manager/backend/internal/models"
)

const (
	cashflowSearchMaxAmountDigits = 15
	cashflowSearchGroupDigits     = 3
	cashflowSearchMaxLeadingGroup = 3
	cashflowSearchCentsPerReal    = 100
)

// CashflowSearch returns one page of classified rows from every month whose description or
// BRL amount matches every term of q, newest date first.
func (s *Service) CashflowSearch(ctx context.Context, q string, page, pageSize int) (models.CashflowTransactionsPage, error) {
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowTransactionsPage{}, err
	}
	items, total := cashflowSearchRows(data, data.classifyAll(), cashflowSearchTerms(q), page, pageSize)
	pageNo, size := cashflowPageBounds(page, pageSize)
	return models.CashflowTransactionsPage{Items: items, Total: total, Page: pageNo, PageSize: size}, nil
}

// cashflowSearchRows filters, orders and pages the rows. Total counts every hit, not only the page.
func cashflowSearchRows(d cashflowData, rows []cashflowClassified, terms []string, page, pageSize int) (items []models.CashflowTransaction, total int) {
	names := cashflowAccountNames(d)

	matched := make([]cashflowClassified, 0, len(rows))
	for _, r := range rows {
		if cashflowSearchMatch(r.Input.Row.Description, r.Result.Cents, terms) {
			matched = append(matched, r)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool { return cashflowNewestFirst(matched[i], matched[j]) })

	page, size := cashflowPageBounds(page, pageSize)
	items = make([]models.CashflowTransaction, 0, size)
	if page-1 >= len(matched) {
		return items, len(matched)
	}
	start := (page - 1) * size
	for i := start; i < len(matched) && i < start+size; i++ {
		items = append(items, cashflowTransactionView(matched[i], names[matched[i].Input.Row.AccountID]))
	}
	return items, len(matched)
}

// Terms are split on any whitespace; a query is a conjunction of terms.
func cashflowSearchTerms(q string) []string {
	return strings.Fields(q)
}

// Only pt-BR shapes are accepted, so "4.35" stays a description term instead of a
// misread amount. Cents are dropped because the search compares whole reais.
func cashflowParseAmount(term string) (int64, bool) {
	intPart, decPart, hasComma := strings.Cut(term, ",")
	if hasComma && !cashflowSearchDigits(decPart) {
		return 0, false
	}
	groups := strings.Split(intPart, ".")
	if len(groups) > 1 {
		if len(groups[0]) < 1 || len(groups[0]) > cashflowSearchMaxLeadingGroup || groups[0][0] == '0' {
			return 0, false
		}
		for _, group := range groups[1:] {
			if len(group) != cashflowSearchGroupDigits {
				return 0, false
			}
		}
	}
	digits := strings.Join(groups, "")
	if !cashflowSearchDigits(digits) || len(digits) > cashflowSearchMaxAmountDigits {
		return 0, false
	}
	reais, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, false
	}
	return reais, true
}

func cashflowSearchDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Callers must pass BRL cents (amount_account_currency when present); the
// matcher cannot tell a foreign amount from a BRL one.
func cashflowSearchMatch(description string, cents int64, terms []string) bool {
	if len(terms) == 0 {
		return false
	}
	// Unsigned negation keeps math.MinInt64 exact instead of overflowing.
	absCents := uint64(cents)
	if cents < 0 {
		absCents = -absCents
	}
	reais := absCents / cashflowSearchCentsPerReal
	folded := cashflowFold(description)
	for _, term := range terms {
		if strings.Contains(folded, cashflowFold(term)) {
			continue
		}
		if amount, ok := cashflowParseAmount(term); ok && uint64(amount) == reais {
			continue
		}
		return false
	}
	return true
}
