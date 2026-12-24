package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// Fake data only. The needle is fake match text and the category name is fake; neither may reach a log.

// cashflowPreviewModesNeedle is the match text the fixture rule is created with.
const cashflowPreviewModesNeedle = "FAKE PREVIEW MODES NEEDLE"

// TestCashflowRulePreviewEditDeleteAndSuggestHTTP checks the success path of the edit and delete previews and
// the suggested text for a row, through the handler.
func TestCashflowRulePreviewEditDeleteAndSuggestHTTP(t *testing.T) {
	_, h, seed := newCashflowRuleCreateFixture(t)

	created := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRuleCreatePath, cashflowRuleCreateJSON(t, map[string]any{
		"match": cashflowPreviewModesNeedle, "account_type": "BANK", "result": map[string]any{"category": seed},
	}), true)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status %d: %s", created.Code, created.Body.String())
	}
	rule := mustDecodeJSON[models.CashflowRuleCreated](t, created.Body).Rule

	edit := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRulePreviewPath, cashflowRuleCreateJSON(t, map[string]any{
		"rule_id": rule.ID, "match": cashflowPreviewModesNeedle, "account_type": "BANK", "result": map[string]any{"category": seed},
	}), true)
	if edit.Code != http.StatusOK {
		t.Fatalf("edit preview status %d: %s", edit.Code, edit.Body.String())
	}
	got := mustDecodeJSON[models.CashflowRulePreview](t, edit.Body)
	if got.Overlap == nil || got.Delete != nil || got.TransactionDecided != nil || got.TransactionReason != nil {
		t.Fatalf("edit preview shape = %+v, want overlap only", got)
	}
	if got.Total == 0 {
		t.Fatalf("edit preview total = 0, want the bank rows")
	}

	del := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRulePreviewPath, cashflowRuleCreateJSON(t, map[string]any{
		"rule_id": rule.ID,
	}), true)
	if del.Code != http.StatusOK {
		t.Fatalf("delete preview status %d: %s", del.Code, del.Body.String())
	}
	gotDelete := mustDecodeJSON[models.CashflowRulePreview](t, del.Body)
	if gotDelete.Delete == nil || gotDelete.Overlap != nil || gotDelete.TransactionDecided != nil {
		t.Fatalf("delete preview shape = %+v, want delete only", gotDelete)
	}

	suggest := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRulePreviewPath, cashflowRuleCreateJSON(t, map[string]any{
		"account_type": "BANK", "transaction_id": cashflowRuleCreateRowID, "result": map[string]any{"category": seed},
	}), true)
	if suggest.Code != http.StatusOK {
		t.Fatalf("suggest status %d: %s", suggest.Code, suggest.Body.String())
	}
	gotSuggest := mustDecodeJSON[models.CashflowRulePreview](t, suggest.Body)
	if gotSuggest.SuggestedMatch == nil || *gotSuggest.SuggestedMatch == "" {
		t.Fatalf("suggested_match missing: %s", suggest.Body.String())
	}
	if gotSuggest.TransactionDecided == nil || *gotSuggest.TransactionDecided {
		t.Fatalf("transaction_decided = %v, want false before text is typed", gotSuggest.TransactionDecided)
	}
	if gotSuggest.Changed != 0 || len(gotSuggest.Months) != 0 {
		t.Fatalf("suggest changed rows or months: %+v", gotSuggest)
	}
}

// TestCashflowRulePreviewSuggestReasonHTTP asks for a reason with no text and no result, as the form does before the
// owner types anything.
func TestCashflowRulePreviewSuggestReasonHTTP(t *testing.T) {
	_, h, _ := newCashflowRuleCreateFixture(t)
	rec := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRulePreviewPath, cashflowRuleCreateJSON(t, map[string]any{
		"account_type": "BANK", "transaction_id": cashflowRuleCreateRowID,
	}), true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	got := mustDecodeJSON[models.CashflowRulePreview](t, rec.Body)
	if got.TransactionReason == nil || *got.TransactionReason != "Choose what similar transactions should become." {
		t.Fatalf("reason = %v, want the no-result reason", got.TransactionReason)
	}
	if got.SuggestedMatch == nil {
		t.Fatalf("suggested_match missing: %s", rec.Body.String())
	}
}

// TestCashflowRulePreviewLogsNeverCarryNeedles runs the edit, delete, suggest and refused previews and creates, and
// checks the logs hold none of the fake match text, category name, row description or suggested text.
func TestCashflowRulePreviewLogsNeverCarryNeedles(t *testing.T) {
	database, h, seed := newCashflowRuleCreateFixture(t)
	logs := captureLogs(t)

	var rowDesc string
	if err := database.QueryRow(`SELECT description FROM transactions WHERE id = ?`, cashflowRuleCreateRowID).Scan(&rowDesc); err != nil {
		t.Fatalf("read row description: %v", err)
	}
	if rowDesc == "" {
		t.Fatal("fixture row has no description")
	}

	created := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRuleCreatePath, cashflowRuleCreateJSON(t, map[string]any{
		"match": cashflowPreviewModesNeedle, "account_type": "BANK", "result": map[string]any{"category": seed},
	}), true)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status %d: %s", created.Code, created.Body.String())
	}
	rule := mustDecodeJSON[models.CashflowRuleCreated](t, created.Body).Rule

	suggest := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRulePreviewPath, cashflowRuleCreateJSON(t, map[string]any{
		"account_type": "BANK", "transaction_id": cashflowRuleCreateRowID, "result": map[string]any{"category": seed},
	}), true)
	suggested := mustDecodeJSON[models.CashflowRulePreview](t, suggest.Body)
	if suggested.SuggestedMatch == nil || *suggested.SuggestedMatch == "" {
		t.Fatalf("no suggestion: %s", suggest.Body.String())
	}

	bodies := []string{
		cashflowRuleCreateJSON(t, map[string]any{"rule_id": rule.ID, "match": cashflowPreviewModesNeedle, "account_type": "BANK", "result": map[string]any{"category": seed}}),
		cashflowRuleCreateJSON(t, map[string]any{"rule_id": rule.ID}),
		cashflowRuleCreateJSON(t, map[string]any{"account_type": "BANK", "transaction_id": cashflowRuleCreateRowID, "result": map[string]any{"category": seed}}),
		cashflowRuleCreateJSON(t, map[string]any{"match": *suggested.SuggestedMatch, "account_type": "BANK", "transaction_id": cashflowRuleCreateRowID, "result": map[string]any{"category": seed}}),
		cashflowRuleCreateJSON(t, map[string]any{"rule_id": "r-0a0aff", "match": cashflowPreviewModesNeedle, "account_type": "BANK", "result": map[string]any{"category": seed}}),
	}
	for _, body := range bodies {
		rec := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRulePreviewPath, body, true)
		if rec.Code >= http.StatusInternalServerError {
			t.Fatalf("preview status %d: %s", rec.Code, rec.Body.String())
		}
	}

	// A save with the suggested text takes the row; a save without a reason-free result is refused.
	taken := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRuleCreatePath, cashflowRuleCreateJSON(t, map[string]any{
		"match": *suggested.SuggestedMatch, "account_type": "BANK", "transaction_id": cashflowRuleCreateRowID, "result": map[string]any{"category": seed},
	}), true)
	if taken.Code != http.StatusCreated {
		t.Fatalf("create with suggested text: status %d, want 201: %s", taken.Code, taken.Body.String())
	}
	refused := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRuleCreatePath, cashflowRuleCreateJSON(t, map[string]any{
		"match": *suggested.SuggestedMatch, "account_type": "BANK", "transaction_id": cashflowRuleCreateRowID, "result": map[string]any{},
	}), true)
	if refused.Code != http.StatusBadRequest || cashflowRuleEditHTTPDetailOf(t, refused) != "rule does not apply to this transaction" {
		t.Fatalf("create without result: status %d body %s", refused.Code, refused.Body.String())
	}

	for _, needle := range []string{cashflowPreviewModesNeedle, seed, rowDesc, *suggested.SuggestedMatch} {
		if strings.Contains(logs.String(), needle) {
			t.Fatalf("logs carry %q: %s", needle, logs.String())
		}
	}
}
