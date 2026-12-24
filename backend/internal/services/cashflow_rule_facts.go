package services

import (
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// cashflowRuleFactsByID gives the facts of every valid rule in d.Rules, by id. An invalid rule has no entry.
func cashflowRuleFactsByID(d cashflowData, rows []cashflowClassified) map[string]models.CashflowRuleFacts {
	scan := newCashflowFactsScan(d, rows)
	out := make(map[string]models.CashflowRuleFacts, len(d.Rules))
	for i, rule := range d.Rules {
		out[rule.Rule.ID] = scan.at(i)
	}
	return out
}

// cashflowRuleFactsOf gives the facts of the one valid rule with id, and false when no valid rule has it.
func cashflowRuleFactsOf(d cashflowData, rows []cashflowClassified, id string) (models.CashflowRuleFacts, bool) {
	for i, rule := range d.Rules {
		if rule.Rule.ID == id {
			return newCashflowFactsScan(d, rows).at(i), true
		}
	}
	return models.CashflowRuleFacts{}, false
}

// cashflowFactsScan is what every rule's facts read per row, worked out once: the effective input, its folded
// description and its outcome with every rule, as if posted.
type cashflowFactsScan struct {
	d        cashflowData
	rows     []cashflowClassified
	inputs   []cashflowInput
	folded   []string
	outcomes []cashflowResult
}

// newCashflowFactsScan classifies a committed row once, as posted, and reuses it for every rule.
func newCashflowFactsScan(d cashflowData, rows []cashflowClassified) cashflowFactsScan {
	s := cashflowFactsScan{
		d:        d,
		rows:     rows,
		inputs:   make([]cashflowInput, len(rows)),
		folded:   make([]string, len(rows)),
		outcomes: make([]cashflowResult, len(rows)),
	}
	for i, row := range rows {
		in := d.effectiveInput(row.Input)
		s.inputs[i] = in
		s.folded[i] = cashflowFold(in.Row.Description)
		s.outcomes[i] = row.Result
		if cashflowIsCommitted(in) {
			s.outcomes[i] = cashflowAsPosted(in, d.Rules)
		}
	}
	return s
}

// at counts the rows d.Rules[index] fits. Each row that fits but that the rule does not
// decide counts once, under the first part that applies: edited by hand, protected, future, or covered by a
// newer rule. The parts add up to Fits. Rules are newest first, so the rules before index are the newer ones.
// NotNeeded needs a decided row and no decided row, posted or committed, that changes without this rule.
func (s cashflowFactsScan) at(index int) models.CashflowRuleFacts {
	rule := s.d.Rules[index]
	newer := s.d.Rules[:index]
	without := cashflowRulesWithout(s.d.Rules, index)
	var f models.CashflowRuleFacts
	changed := false
	for i, row := range s.rows {
		in := s.inputs[i]
		if !cashflowRuleFits(in, s.folded[i], rule) {
			continue
		}
		f.Fits++
		if s.outcomes[i].RuleID == rule.Rule.ID && !cashflowSameOutcome(cashflowAsPosted(in, without), s.outcomes[i]) {
			changed = true
		}
		switch {
		case row.Result.RuleID == rule.Rule.ID:
			f.Decided++
		case cashflowKindOverridden(in) || cashflowCategoryExists(in):
			f.Edited++
		case cashflowProtectedRow(in):
			f.Protected++
		case cashflowIsCommitted(in):
			f.Future++
		case cashflowNewerFits(in, s.folded[i], newer):
			f.Newer++
		}
	}
	f.NotNeeded = f.Decided > 0 && !changed
	return f
}

// cashflowRulesWithout is rules without the one at index, in the same order.
func cashflowRulesWithout(rules []db.ResolvedCashflowRule, index int) []db.ResolvedCashflowRule {
	out := make([]db.ResolvedCashflowRule, 0, len(rules)-1)
	out = append(out, rules[:index]...)
	return append(out, rules[index+1:]...)
}

// cashflowAsPosted classifies in as if it were posted, under rules. A committed row then gets the outcome it
// will have on its date; a posted row is unchanged.
func cashflowAsPosted(in cashflowInput, rules []db.ResolvedCashflowRule) cashflowResult {
	in.Today = ""
	in.Rules = rules
	return classifyCashflow(in)
}

// cashflowNewerFits reports whether a newer rule takes a row no exclusion covers.
func cashflowNewerFits(in cashflowInput, folded string, newer []db.ResolvedCashflowRule) bool {
	for _, rule := range newer {
		if cashflowRuleFits(in, folded, rule) {
			return true
		}
	}
	return false
}
