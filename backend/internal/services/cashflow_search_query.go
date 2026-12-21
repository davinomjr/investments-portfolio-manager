package services

import "strings"

// cashflowSearchMaxTerms bounds the work per request: every term is checked against every row.
const cashflowSearchMaxTerms = 20

// ValidCashflowSearchTerms reports whether q has no more than cashflowSearchMaxTerms terms.
func ValidCashflowSearchTerms(q string) bool {
	return len(cashflowSearchTerms(q)) <= cashflowSearchMaxTerms
}

// cashflowSearchQuery is the request's terms in matcher form. Folding and amount parsing run
// once per term here, not once per row.
type cashflowSearchQuery struct {
	folded   []string
	reais    []int64
	isAmount []bool
}

func newCashflowSearchQuery(terms []string) cashflowSearchQuery {
	q := cashflowSearchQuery{
		folded:   make([]string, 0, len(terms)),
		reais:    make([]int64, 0, len(terms)),
		isAmount: make([]bool, 0, len(terms)),
	}
	for _, term := range terms {
		amount, ok := cashflowParseAmount(term)
		q.folded = append(q.folded, cashflowFold(term))
		q.reais = append(q.reais, amount)
		q.isAmount = append(q.isAmount, ok)
	}
	return q
}

// match has the same rule as cashflowSearchMatch: every term must be a description
// fragment or the whole-reais amount. cents must be the classified BRL amount.
func (q cashflowSearchQuery) match(description string, cents int64) bool {
	if len(q.folded) == 0 {
		return false
	}
	absCents := uint64(cents)
	if cents < 0 {
		absCents = -absCents
	}
	reais := absCents / cashflowSearchCentsPerReal
	folded := cashflowFold(description)
	for i, term := range q.folded {
		if strings.Contains(folded, term) {
			continue
		}
		if q.isAmount[i] && uint64(q.reais[i]) == reais {
			continue
		}
		return false
	}
	return true
}
