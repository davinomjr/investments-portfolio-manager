package httpapi

import (
	"log"
	"net/http"
	"net/url"
	"regexp"

	"investments-portfolio-manager/backend/internal/services"
)

// Query parameter names and their fixed 400 details. A detail never echoes the value.
const (
	cashflowTxParamMonth     = "month"
	cashflowTxParamCategory  = "category"
	cashflowTxParamBucket    = "bucket"
	cashflowTxParamPage      = "page"
	cashflowTxParamPageSize  = "page_size"
	cashflowTxDetailMonth    = "invalid month"
	cashflowTxDetailCategory = "invalid category"
	cashflowTxDetailBucket   = "invalid bucket"
	cashflowTxDetailPage     = "invalid page"
	cashflowTxDetailPageSize = "invalid page_size"
)

// handleCashflowSummary returns the cash flow summary for the configured items. Money is
// integer centavos. A failed load or a conservation mismatch answers 500 with fixed text;
// the log carries no error text either, so no SQL or amounts reach the client or the log.
func (s *Server) handleCashflowSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := s.Service.CashflowSummary(r.Context())
	if err != nil {
		log.Printf("cashflow: summary failed")
		writeErr(w, "could not load cash flow summary", http.StatusInternalServerError)
		return
	}
	writeJSON(w, summary, nil, http.StatusOK)
}

// cashflowMonthPattern is YYYY-MM. The month range is checked by the regexp so "2026-13" fails.
var cashflowMonthPattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// handleCashflowTransactions returns one page of classified rows, the row-level drill-down
// behind the summary. Parameter errors answer 400 with a fixed detail that never echoes
// the value. A failed load answers 500 with fixed text and a fixed log line.
func (s *Server) handleCashflowTransactions(w http.ResponseWriter, r *http.Request) {
	f, bad := parseCashflowTransactionFilter(r.URL.Query())
	if bad != "" {
		writeErr(w, bad, http.StatusBadRequest)
		return
	}
	page, err := s.Service.CashflowTransactions(r.Context(), f)
	if err != nil {
		log.Printf("cashflow: transactions failed")
		writeErr(w, "could not load cash flow transactions", http.StatusInternalServerError)
		return
	}
	writeJSON(w, page, nil, http.StatusOK)
}

// parseCashflowTransactionFilter returns the filter, or the fixed detail for the first bad
// parameter. A parameter that is present but empty is bad.
func parseCashflowTransactionFilter(q url.Values) (services.CashflowTransactionFilter, string) {
	var f services.CashflowTransactionFilter
	if q.Has(cashflowTxParamMonth) {
		if !cashflowMonthPattern.MatchString(q.Get(cashflowTxParamMonth)) {
			return f, cashflowTxDetailMonth
		}
		f.Month = q.Get(cashflowTxParamMonth)
	}
	if q.Has(cashflowTxParamCategory) {
		if q.Get(cashflowTxParamCategory) == "" {
			return f, cashflowTxDetailCategory
		}
		f.Category = q.Get(cashflowTxParamCategory)
	}
	if q.Has(cashflowTxParamBucket) {
		if !services.ValidCashflowBucket(q.Get(cashflowTxParamBucket)) {
			return f, cashflowTxDetailBucket
		}
		f.Bucket = q.Get(cashflowTxParamBucket)
	}
	f.Page = 1
	if q.Has(cashflowTxParamPage) {
		n, ok := parseUnsigned(q.Get(cashflowTxParamPage))
		if !ok || n < 1 {
			return f, cashflowTxDetailPage
		}
		f.Page = n
	}
	if q.Has(cashflowTxParamPageSize) {
		n, ok := parseUnsigned(q.Get(cashflowTxParamPageSize))
		if !ok || n < 1 {
			return f, cashflowTxDetailPageSize
		}
		f.PageSize = n
	}
	return f, ""
}
