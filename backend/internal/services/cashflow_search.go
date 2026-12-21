package services

import (
	"strconv"
	"strings"
)

const (
	cashflowSearchMaxAmountDigits = 15
	cashflowSearchGroupDigits     = 3
	cashflowSearchMaxLeadingGroup = 3
	cashflowSearchCentsPerReal    = 100
)

// Terms are split on any whitespace; a query is a conjunction of terms.
func cashflowSearchTerms(q string) []string {
	return strings.Fields(q)
}

// Only pt-BR shapes are accepted, so "4.35" stays a description term instead of a
// misread amount. Cents are dropped because the search compares whole reais.
func cashflowParseAmount(term string) (int64, bool) {
	intPart, decPart, hasComma := strings.Cut(term, ",")
	if hasComma && !cashflowSearchDigits(decPart) {
		return 0, false
	}
	groups := strings.Split(intPart, ".")
	if len(groups) > 1 {
		if len(groups[0]) < 1 || len(groups[0]) > cashflowSearchMaxLeadingGroup {
			return 0, false
		}
		for _, group := range groups[1:] {
			if len(group) != cashflowSearchGroupDigits {
				return 0, false
			}
		}
	}
	digits := strings.Join(groups, "")
	if !cashflowSearchDigits(digits) || len(digits) > cashflowSearchMaxAmountDigits {
		return 0, false
	}
	reais, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, false
	}
	return reais, true
}

func cashflowSearchDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Amount terms compare against the absolute BRL amount, so a foreign-currency
// row whose cents happen to equal a typed value does not match.
func cashflowSearchMatch(description string, cents int64, terms []string) bool {
	if len(terms) == 0 {
		return false
	}
	if cents < 0 {
		cents = -cents
	}
	reais := cents / cashflowSearchCentsPerReal
	folded := cashflowFold(description)
	for _, term := range terms {
		if strings.Contains(folded, cashflowFold(term)) {
			continue
		}
		if amount, ok := cashflowParseAmount(term); ok && amount == reais {
			continue
		}
		return false
	}
	return true
}
