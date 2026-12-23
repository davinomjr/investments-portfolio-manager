package services

import (
	"errors"
	"fmt"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// cashflowRuleCounts counts, per configured rule, the rows it decided, the rows whose outcome it
// changed against the same row without rules, and the rows it would decide but for a category-only
// edit. Each row counts under the first rule that takes it. Output follows the configured order.
func (d cashflowData) cashflowRuleCounts(rows []cashflowClassified) []models.CashflowRuleCounts {
	out := make([]models.CashflowRuleCounts, 0, len(d.Rules))
	index := make(map[string]int, len(d.Rules))
	for _, r := range d.Rules {
		index[r.Rule.ID] = len(out)
		out = append(out, models.CashflowRuleCounts{ID: r.Rule.ID, Match: r.Rule.Match})
	}
	for _, row := range rows {
		in := d.effectiveInput(row.Input)
		if id := row.Result.RuleID; id != "" {
			i := index[id]
			out[i].Applied++
			in.Rules = nil
			if !cashflowSameOutcome(classifyCashflowNoRule(in), row.Result) {
				out[i].Changed++
			}
			continue
		}
		if rule, ok := cashflowRuleSkipped(in); ok {
			out[index[rule.Rule.ID]].Skipped++
		}
	}
	return out
}

// cashflowSameOutcome compares what the owner sees: bucket, sub, category and review reason.
func cashflowSameOutcome(a, b cashflowResult) bool {
	return a.Bucket == b.Bucket && a.Sub == b.Sub && a.Category == b.Category && a.ReviewReason == b.ReviewReason
}

// cashflowSkippedRuleWarnings warns on each stored rule the validator refused, with its match text,
// so the owner can find and fix or delete it. The rule does not apply; older rules still do.
func cashflowSkippedRuleWarnings(skipped []db.SkippedCashflowRule) []models.CashflowWarning {
	out := []models.CashflowWarning{}
	for _, s := range skipped {
		out = append(out, models.CashflowWarning{
			Code:    models.CashflowWarningRuleSkipped,
			Message: fmt.Sprintf("Rule %q is not applied: %s.", s.Match, s.Problem),
		})
	}
	return out
}

// cashflowRuleWarnings warns on a rule that decided no row or changed none. Messages carry the match text.
// A rule whose only rows are kept by category-only edits matches rows, so it gets no warning.
func cashflowRuleWarnings(counts []models.CashflowRuleCounts) []models.CashflowWarning {
	out := []models.CashflowWarning{}
	for _, c := range counts {
		if c.Applied == 0 {
			if c.Skipped > 0 {
				continue
			}
			out = append(out, models.CashflowWarning{
				Code:    models.CashflowWarningRuleUnmatched,
				Message: fmt.Sprintf("Rule %q matches no rows.", c.Match),
			})
			continue
		}
		if c.Changed == 0 {
			out = append(out, models.CashflowWarning{
				Code:    models.CashflowWarningRuleUnchanged,
				Message: fmt.Sprintf("Rule %q changes no rows.", c.Match),
			})
		}
	}
	return out
}

// cashflowRulesImportStatus reports a failed startup import. Only a validation failure names its rule.
func cashflowRulesImportStatus(failure error) models.CashflowRulesImport {
	if failure == nil {
		return models.CashflowRulesImport{}
	}
	status := models.CashflowRulesImport{Failed: true}
	var importErr *db.CashflowImportError
	if errors.As(failure, &importErr) {
		status.Rule = importErr.ValidationRule()
	}
	return status
}
