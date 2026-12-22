package httpapi

import (
	"log"
	"net/http"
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
