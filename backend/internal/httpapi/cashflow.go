package httpapi

import (
	"log"
	"net/http"
	"net/url"
	"regexp"

	"investments-portfolio-manager/backend/internal/services"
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
	if q.Has("month") {
		if !cashflowMonthPattern.MatchString(q.Get("month")) {
			return f, "invalid month"
		}
		f.Month = q.Get("month")
	}
	if q.Has("category") {
		if q.Get("category") == "" {
			return f, "invalid category"
		}
		f.Category = q.Get("category")
	}
	if q.Has("bucket") {
		if !services.ValidCashflowBucket(q.Get("bucket")) {
			return f, "invalid bucket"
		}
		f.Bucket = q.Get("bucket")
	}
	f.Page = 1
	if q.Has("page") {
		n, ok := parseUnsigned(q.Get("page"))
		if !ok || n < 1 {
			return f, "invalid page"
		}
		f.Page = n
	}
	if q.Has("page_size") {
		n, ok := parseUnsigned(q.Get("page_size"))
		if !ok || n < 1 {
			return f, "invalid page_size"
		}
		f.PageSize = n
	}
	return f, ""
}
