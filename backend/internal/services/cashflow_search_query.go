package services

import "strings"

// cashflowSearchMaxTerms bounds the work per request: every term is checked against every row.
const cashflowSearchMaxTerms = 20

// CashflowSearchMaxQueryBytes caps a query in UTF-8 bytes, on the page and on the connector.
const CashflowSearchMaxQueryBytes = 200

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
	folded := cashflowFold(description)
	return q.every(cents, true, func(i int) bool { return strings.Contains(folded, q.folded[i]) })
}

// every reports whether each term is found by inText or is the whole-reais amount. Without
// hasAmount no term matches by amount.
func (q cashflowSearchQuery) every(cents int64, hasAmount bool, inText func(term int) bool) bool {
	if len(q.folded) == 0 {
		return false
	}
	absCents := uint64(cents)
	if cents < 0 {
		absCents = -absCents
	}
	reais := absCents / cashflowSearchCentsPerReal
	for i := range q.folded {
		if inText(i) {
			continue
		}
		if hasAmount && q.isAmount[i] && uint64(q.reais[i]) == reais {
			continue
		}
		return false
	}
	return true
}
