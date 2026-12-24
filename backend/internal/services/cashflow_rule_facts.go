package services

import (
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// cashflowRuleFactsByID gives the facts of every valid rule in d.Rules, by id. An invalid rule has no entry.
func cashflowRuleFactsByID(d cashflowData, rows []cashflowClassified) map[string]models.CashflowRuleFacts {
	out := make(map[string]models.CashflowRuleFacts, len(d.Rules))
	for i, rule := range d.Rules {
		out[rule.Rule.ID] = cashflowRuleFactsAt(d, rows, i)
	}
	return out
}

// cashflowRuleFactsAt counts the rows d.Rules[index] fits. Each row that fits but that the rule does not
// decide counts once, under the first part that applies: edited by hand, protected, future, or covered by a
// newer rule. The parts add up to Fits. Rules are newest first, so the rules before index are the newer ones.
func cashflowRuleFactsAt(d cashflowData, rows []cashflowClassified, index int) models.CashflowRuleFacts {
	rule := d.Rules[index]
	newer := d.Rules[:index]
	var f models.CashflowRuleFacts
	for _, row := range rows {
		in := d.effectiveInput(row.Input)
		if !cashflowRuleFits(in, rule) {
			continue
		}
		f.Fits++
		switch {
		case row.Result.RuleID == rule.Rule.ID:
			f.Decided++
		case cashflowKindOverridden(in) || cashflowCategoryExists(in):
			f.Edited++
		case cashflowProtectedRow(in):
			f.Protected++
		case cashflowIsCommitted(in):
			f.Future++
		case cashflowNewerFits(in, newer):
			f.Newer++
		}
	}
	return f
}

// cashflowNewerFits reports whether a newer rule takes a row no exclusion covers.
func cashflowNewerFits(in cashflowInput, newer []db.ResolvedCashflowRule) bool {
	in.Rules = newer
	_, ok := cashflowRuleMatch(in)
	return ok
}
