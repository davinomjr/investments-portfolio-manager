package httpapi

import (
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
)

// A through_day is a day of the month, so it runs from the first day to the last possible one.
const (
	cashflowTxMinThroughDay = 1
	cashflowTxMaxThroughDay = 31
)

// The override body is a few short fields, so 4 KiB is generous and keeps a flood out of memory.
const (
	cashflowOverrideMaxBodyBytes = 4 << 10
	cashflowOverrideDetailBody   = "invalid override"
	cashflowOverrideDetailMiss   = "transaction not found"
	cashflowOverrideDetailSave   = "could not save override"
)

// handleCashflowOverride applies a partial update to one transaction's owner override. A
// malformed body or a patch the rules reject answers 400 with a fixed detail that never echoes
// the body or the id. A row that is not in scope answers 404; any other failure is logged
// without its error text and answers 500.
func (s *Server) handleCashflowOverride(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeErr(w, cashflowOverrideDetailMiss, http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cashflowOverrideMaxBodyBytes))
	if err != nil {
		writeErr(w, cashflowOverrideDetailBody, http.StatusBadRequest)
		return
	}
	patch, err := services.ParseCashflowOverridePatch(body)
	if err != nil {
		writeErr(w, cashflowOverrideDetailBody, http.StatusBadRequest)
		return
	}
	item, err := s.Service.PatchCashflowOverride(r.Context(), id, patch)
	if err == nil {
		writeJSON(w, item, nil, http.StatusOK)
		return
	}
	if errors.Is(err, services.ErrCashflowTransactionNotFound) {
		writeErr(w, cashflowOverrideDetailMiss, http.StatusNotFound)
		return
	}
	// A new category's refusals (taken, invalid name) carry their rule-save texts and statuses.
	if detail, status, ok := services.CashflowRuleRejection(err); ok {
		writeErr(w, detail, status)
		return
	}
	if detail, ok := services.CashflowOverrideRejection(err); ok {
		writeErr(w, detail, http.StatusBadRequest)
		return
	}
	log.Printf("cashflow: override save failed")
	writeErr(w, cashflowOverrideDetailSave, http.StatusInternalServerError)
}

// cashflowRuleMaxBodyBytes caps a rule save body; a rule is a few short fields.
const (
	cashflowRuleMaxBodyBytes   = 4 << 10
	cashflowRuleDetailSave     = "could not save rule"
	cashflowCategoryDetailName = "invalid category name"
	cashflowCategoryDetailMiss = "category not found"
	cashflowCategoryDetailSave = "could not delete category"
)

// handleCashflowRuleCreate stores a rule and answers 201 with the rule and its counts. A malformed body,
// a rule the validator refuses and a row the rule does not take answer 400 with a fixed detail; a
// duplicate category answers 409. The match text is never logged or echoed.
func (s *Server) handleCashflowRuleCreate(w http.ResponseWriter, r *http.Request) {
	body, ok := readCashflowRuleBody(w, r)
	if !ok {
		return
	}
	draft, err := services.ParseCashflowRuleBody(body)
	if err != nil {
		writeRuleError(w, err)
		return
	}
	created, err := s.Service.CreateCashflowRule(r.Context(), draft)
	if err != nil {
		writeRuleError(w, err)
		return
	}
	writeJSON(w, created, nil, http.StatusCreated)
}

// handleCashflowRuleUpdate replaces a rule's shape at the revision the body names and answers 200 with the
// rule and its counts. A missing id answers 404, a stale revision 409.
func (s *Server) handleCashflowRuleUpdate(w http.ResponseWriter, r *http.Request) {
	body, ok := readCashflowRuleBody(w, r)
	if !ok {
		return
	}
	edit, err := services.ParseCashflowRuleEditBody(body)
	if err != nil {
		writeRuleError(w, err)
		return
	}
	updated, err := s.Service.UpdateCashflowRule(r.Context(), r.PathValue("id"), edit)
	if err != nil {
		writeRuleError(w, err)
		return
	}
	writeJSON(w, updated, nil, http.StatusOK)
}

// handleCashflowRuleDelete removes a rule at the revision the body names and answers 204. It works for any
// stored rule, including one the validator refuses.
func (s *Server) handleCashflowRuleDelete(w http.ResponseWriter, r *http.Request) {
	body, ok := readCashflowRuleBody(w, r)
	if !ok {
		return
	}
	revision, err := services.ParseCashflowRuleRevision(body)
	if err != nil {
		writeRuleError(w, err)
		return
	}
	if err := s.Service.DeleteCashflowRule(r.Context(), r.PathValue("id"), revision); err != nil {
		writeRuleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleCashflowCategoryDelete removes an owner category named in the body. It answers 204, 404 for a name
// that is not an owner category (seed categories included), 409 while an override of an existing transaction
// or a stored rule names it, and 400 for a malformed body. The name is never logged or echoed.
func (s *Server) handleCashflowCategoryDelete(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cashflowRuleMaxBodyBytes))
	if err != nil {
		writeErr(w, cashflowCategoryDetailName, http.StatusBadRequest)
		return
	}
	name, err := services.ParseCashflowCategoryDelete(body)
	if err != nil {
		writeErr(w, cashflowCategoryDetailName, http.StatusBadRequest)
		return
	}
	err = s.Service.DeleteCashflowOwnerCategory(r.Context(), name)
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if errors.Is(err, services.ErrCashflowCategoryNotFound) {
		writeErr(w, cashflowCategoryDetailMiss, http.StatusNotFound)
		return
	}
	if detail, status, ok := services.CashflowRuleRejection(err); ok {
		writeErr(w, detail, status)
		return
	}
	log.Printf("cashflow: category delete failed")
	writeErr(w, cashflowCategoryDetailSave, http.StatusInternalServerError)
}

// readCashflowRuleBody reads a rule request body up to the size cap. On failure it has answered already.
func readCashflowRuleBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cashflowRuleMaxBodyBytes))
	if err != nil {
		writeRuleError(w, services.ErrCashflowRuleInvalid)
		return nil, false
	}
	return body, true
}

// writeRuleError answers a failed rule save with its fixed detail and status. Only a failure with no fixed
// text is logged, and the log line carries no error text.
func writeRuleError(w http.ResponseWriter, err error) {
	if errors.Is(err, services.ErrCashflowTransactionNotFound) {
		writeErr(w, cashflowOverrideDetailMiss, http.StatusNotFound)
		return
	}
	if errors.Is(err, services.ErrCashflowRuleNotFound) {
		writeErr(w, cashflowTxDetailRuleNotFound, http.StatusNotFound)
		return
	}
	if detail, status, ok := services.CashflowRuleRejection(err); ok {
		writeErr(w, detail, status)
		return
	}
	log.Printf("cashflow: rule save failed")
	writeErr(w, cashflowRuleDetailSave, http.StatusInternalServerError)
}

// Query parameter names and their fixed 400 details. A detail never echoes the value.
const (
	cashflowTxParamMonth         = "month"
	cashflowTxParamCategory      = "category"
	cashflowTxParamBucket        = "bucket"
	cashflowTxParamSub           = "sub"
	cashflowTxParamThroughDay    = "through_day"
	cashflowTxParamPage          = "page"
	cashflowTxParamPageSize      = "page_size"
	cashflowTxParamRuleID        = "rule_id"
	cashflowTxParamDoubleCount   = "double_count"
	cashflowTxDetailMonth        = "invalid month"
	cashflowTxDetailCategory     = "invalid category"
	cashflowTxDetailBucket       = "invalid bucket"
	cashflowTxDetailSub          = "invalid sub"
	cashflowTxDetailThroughDay   = "invalid through_day"
	cashflowTxDetailPage         = "invalid page"
	cashflowTxDetailPageSize     = "invalid page_size"
	cashflowTxDetailRuleID       = "invalid rule_id"
	cashflowTxDetailDoubleCount  = "invalid double_count"
	cashflowTxDetailRuleNotFound = "rule not found"

	cashflowReviewParamReason  = "reason"
	cashflowReviewDetailReason = "invalid reason"

	cashflowSearchParamQuery  = "q"
	cashflowSearchDetailQuery = "invalid q"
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
	if errors.Is(err, services.ErrCashflowRuleNotFound) {
		writeErr(w, cashflowTxDetailRuleNotFound, http.StatusNotFound)
		return
	}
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
	if q.Has(cashflowTxParamSub) {
		if !services.ValidCashflowSub(q.Get(cashflowTxParamSub)) {
			return f, cashflowTxDetailSub
		}
		f.Sub = q.Get(cashflowTxParamSub)
	}
	if q.Has(cashflowTxParamRuleID) {
		if q.Get(cashflowTxParamRuleID) == "" {
			return f, cashflowTxDetailRuleID
		}
		f.RuleID = q.Get(cashflowTxParamRuleID)
	}
	if q.Has(cashflowTxParamThroughDay) {
		day, ok := parseUnsigned(q.Get(cashflowTxParamThroughDay))
		if !ok || day < cashflowTxMinThroughDay || day > cashflowTxMaxThroughDay {
			return f, cashflowTxDetailThroughDay
		}
		f.ThroughDay = day
	}
	if q.Has(cashflowTxParamDoubleCount) {
		if q.Get(cashflowTxParamDoubleCount) != "1" {
			return f, cashflowTxDetailDoubleCount
		}
		f.DoubleCount = true
	}
	page, size, bad := parseCashflowPaging(q)
	if bad != "" {
		return f, bad
	}
	f.Page, f.PageSize = page, size
	return f, ""
}

// parseCashflowPaging reads page and page_size. An absent parameter keeps its default (page 1,
// size 0 for the service default); a present but invalid one returns its fixed detail.
// Shared by the row-level endpoints.
func parseCashflowPaging(q url.Values) (page, size int, bad string) {
	page = 1
	if q.Has(cashflowTxParamPage) {
		n, ok := parseUnsigned(q.Get(cashflowTxParamPage))
		if !ok || n < 1 {
			return 0, 0, cashflowTxDetailPage
		}
		page = n
	}
	if q.Has(cashflowTxParamPageSize) {
		n, ok := parseUnsigned(q.Get(cashflowTxParamPageSize))
		if !ok || n < 1 {
			return 0, 0, cashflowTxDetailPageSize
		}
		size = n
	}
	return page, size, ""
}

// handleCashflowRules returns the stored description rules, newest first, with their counts, the owner
// categories and the import status. A failed read answers 500 with fixed text and no error detail.
func (s *Server) handleCashflowRules(w http.ResponseWriter, r *http.Request) {
	list, err := s.Service.CashflowRulesList(r.Context())
	if err != nil {
		log.Printf("cashflow: rules failed")
		writeErr(w, "could not load cash flow rules", http.StatusInternalServerError)
		return
	}
	writeJSON(w, list, nil, http.StatusOK)
}

// cashflowSearchMaxQueryBytes is checked on the decoded q, after percent-decoding, so a
// percent-encoded value cannot slip past the cap on its raw request length.
const cashflowSearchMaxQueryBytes = services.CashflowSearchMaxQueryBytes

// handleCashflowSearch returns one page of rows from every month matching q. q is required
// and never echoed in an error.
func (s *Server) handleCashflowSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := q.Get(cashflowSearchParamQuery)
	if strings.TrimSpace(query) == "" || len(query) > cashflowSearchMaxQueryBytes || !services.ValidCashflowSearchTerms(query) {
		writeErr(w, cashflowSearchDetailQuery, http.StatusBadRequest)
		return
	}
	page, size, bad := parseCashflowPaging(q)
	if bad != "" {
		writeErr(w, bad, http.StatusBadRequest)
		return
	}
	res, err := s.Service.CashflowSearch(r.Context(), query, page, size)
	if err != nil {
		log.Printf("cashflow: search failed")
		writeErr(w, "could not search cash flow transactions", http.StatusInternalServerError)
		return
	}
	writeJSON(w, res, nil, http.StatusOK)
}

// handleCashflowReview returns one page of the To Review queue. An absent reason is the whole
// queue; a present reason must name a known one, so an empty or unknown value is a 400.
func (s *Server) handleCashflowReview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	reason := ""
	if q.Has(cashflowReviewParamReason) {
		reason = q.Get(cashflowReviewParamReason)
		if !services.ValidCashflowReason(reason) {
			writeErr(w, cashflowReviewDetailReason, http.StatusBadRequest)
			return
		}
	}
	page, size, bad := parseCashflowPaging(q)
	if bad != "" {
		writeErr(w, bad, http.StatusBadRequest)
		return
	}
	res, err := s.Service.CashflowReview(r.Context(), reason, page, size)
	if err != nil {
		log.Printf("cashflow: review failed")
		writeErr(w, "could not load cash flow review", http.StatusInternalServerError)
		return
	}
	writeJSON(w, res, nil, http.StatusOK)
}

// handleCashflowRulePreview answers what a draft rule would change, without writing anything. It takes the
// create body and the page and page_size query parameters. A refused draft answers as create does.
func (s *Server) handleCashflowRulePreview(w http.ResponseWriter, r *http.Request) {
	body, ok := readCashflowRuleBody(w, r)
	if !ok {
		return
	}
	req, err := services.ParseCashflowRulePreviewBody(body)
	if err != nil {
		writeRuleError(w, err)
		return
	}
	page, size, bad := parseCashflowPaging(r.URL.Query())
	if bad != "" {
		writeErr(w, bad, http.StatusBadRequest)
		return
	}
	f := services.CashflowRulePreviewFilter{Page: page, PageSize: size}
	var preview models.CashflowRulePreview
	switch {
	case req.Delete:
		preview, err = s.Service.PreviewCashflowRuleDelete(r.Context(), req.RuleID, f)
	case req.RuleID != "":
		preview, err = s.Service.PreviewCashflowRuleEdit(r.Context(), req.RuleID, req.Draft, f)
	default:
		preview, err = s.Service.PreviewCashflowRule(r.Context(), req.Draft, f)
	}
	if err != nil {
		if errors.Is(err, services.ErrCashflowTransactionNotFound) {
			writeErr(w, cashflowOverrideDetailMiss, http.StatusNotFound)
			return
		}
		if errors.Is(err, services.ErrCashflowRuleNotFound) {
			writeErr(w, cashflowTxDetailRuleNotFound, http.StatusNotFound)
			return
		}
		if detail, status, ok := services.CashflowRuleRejection(err); ok {
			writeErr(w, detail, status)
			return
		}
		log.Printf("cashflow: rule preview failed")
		writeErr(w, cashflowRulePreviewDetailFail, http.StatusInternalServerError)
		return
	}
	writeJSON(w, preview, nil, http.StatusOK)
}

const cashflowRulePreviewDetailFail = "could not preview rule"
