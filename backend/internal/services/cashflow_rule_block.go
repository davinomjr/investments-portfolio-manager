package services

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/textfold"
)

// The reasons a row cannot take a rule, in the order the form checks them. The form shows these texts as they are.
const (
	cashflowBlockIncomeSource = "Rules never change income sources or provider transfers."
	cashflowBlockOwnAccount   = "Rules never change own-account transfers."
	cashflowBlockCardPurchase = "A card purchase can only take a spending category."
	cashflowBlockNoResult     = "Choose what similar transactions should become."
	cashflowBlockShortText    = "The description is too short to match."
	cashflowBlockNoAmount     = "This row has no amount in reais, so a rule cannot decide it."
	cashflowBlockProviderRow  = "Rules never change this provider account row."
)

// cashflowRuleMinRunes is the shortest match text a rule may have, counted after folding and trimming.
const cashflowRuleMinRunes = 3

// cashflowRuleBlock returns the reason the draft cannot take the row, or "" when it can. It reads the row, the
// draft's result, and the category kinds, so a request without text can still be answered. The create save
// refuses every row this reports. A typed text too short to match is not a reason; it is an invalid rule.
func cashflowRuleBlock(in cashflowInput, d CashflowRuleDraft, kinds map[string]string) string {
	if cashflowHasNoAmount(in) {
		return cashflowBlockNoAmount
	}
	if in.AccountType == accountTypeBank && cashflowIncomeSourceRow(in) {
		return cashflowBlockIncomeSource
	}
	if in.AccountType == accountTypeBank && cashflowOwnAccountRow(in) {
		return cashflowBlockOwnAccount
	}
	if cashflowRuleBarred(in) {
		return cashflowBlockProviderRow
	}
	if cashflowFoldedRunes(in.Row.Description) < cashflowRuleMinRunes {
		return cashflowBlockShortText
	}
	if cashflowCardPurchase(in.AccountType, in.Row.Type) && cashflowCardResultNotSpending(d, kinds) {
		return cashflowBlockCardPurchase
	}
	if d.Class == "" && d.Category == "" && d.MoveType == "" {
		return cashflowBlockNoResult
	}
	return ""
}

// cashflowCardResultNotSpending reports a result a card purchase cannot take: a move, another class, or a
// category that is not spending. A spending class is allowed.
func cashflowCardResultNotSpending(d CashflowRuleDraft, kinds map[string]string) bool {
	if d.MoveType != "" || (d.Class != "" && d.Class != classSpending) {
		return true
	}
	return d.Category != "" && kinds[d.Category] != kindSpending
}

// cashflowFoldedRunes counts the characters of s after folding and trimming, the length the rules compare.
func cashflowFoldedRunes(s string) int {
	return utf8.RuneCountInString(strings.TrimSpace(textfold.Fold(s)))
}

// cashflowRuleShapeValid reports whether the account type and direction are ones a rule can have.
func cashflowRuleShapeValid(d CashflowRuleDraft) bool {
	if d.AccountType != config.RuleAccountBank && d.AccountType != config.RuleAccountCredit {
		return false
	}
	return d.Direction == "" || d.Direction == config.RuleDirectionDebit || d.Direction == config.RuleDirectionCredit
}

// cashflowIncomeSourceRow reports a salary, RSU or other-income credit, or a provider-W debit. Rules never
// change them, on bank accounts only.
func cashflowIncomeSourceRow(in cashflowInput) bool {
	if _, ok := cashflowSourceCategory(in.Row.SourceClass); ok && in.Row.Type == txTypeCredit {
		return true
	}
	return in.Row.Type == txTypeDebit && in.Row.SourceClass == sourceProviderOut
}

// cashflowSuggestInstallment is a trailing installment count such as "3/10".
var cashflowSuggestInstallment = regexp.MustCompile(`\d+/\d+$`)

// cashflowSuggestMatch is the text offered for a row when the owner has typed none. The description is split
// where tokens vary, and of the contiguous pieces left (at least 3 characters) it takes the one that matches the
// fewest rows of the same account type and direction; ties go to the longer piece, then the earlier one.
// With no such piece it is the description without its installment count, or the whole description.
func cashflowSuggestMatch(row cashflowInput, rows []cashflowInput) string {
	desc := strings.TrimSpace(row.Row.Description)
	foldedDesc := cashflowFold(desc)
	best, bestCount := "", -1
	for _, piece := range cashflowSuggestPieces(desc) {
		folded := cashflowFold(piece)
		if !strings.Contains(foldedDesc, folded) {
			continue
		}
		count := 0
		for _, other := range rows {
			if other.AccountType == row.AccountType && other.Row.Type == row.Row.Type &&
				strings.Contains(cashflowFold(other.Row.Description), folded) {
				count++
			}
		}
		if bestCount < 0 || count < bestCount || (count == bestCount && cashflowFoldedRunes(piece) > cashflowFoldedRunes(best)) {
			best, bestCount = piece, count
		}
	}
	if best == "" {
		return cashflowSuggestFallback(desc)
	}
	return best
}

// cashflowSuggestFallback drops a trailing installment count when at least 3 characters remain, else keeps desc.
func cashflowSuggestFallback(desc string) string {
	trimmed := strings.TrimRightFunc(cashflowSuggestInstallment.ReplaceAllString(desc, ""), unicode.IsSpace)
	if cashflowFoldedRunes(trimmed) >= cashflowRuleMinRunes {
		return trimmed
	}
	return desc
}

// cashflowSuggestPieces returns the runs of stable tokens, each a contiguous substring of desc with at least
// 3 characters. A run ends at the first token that varies, and it keeps the separators between its tokens.
func cashflowSuggestPieces(desc string) []string {
	var pieces []string
	runStart, runEnd := -1, -1
	flush := func() {
		if runStart >= 0 && cashflowFoldedRunes(desc[runStart:runEnd]) >= cashflowRuleMinRunes {
			pieces = append(pieces, desc[runStart:runEnd])
		}
		runStart, runEnd = -1, -1
	}
	for _, tok := range cashflowSuggestTokens(desc) {
		if tok.varies {
			flush()
			continue
		}
		if runStart < 0 {
			runStart = tok.start
		}
		runEnd = tok.end
	}
	flush()
	return pieces
}

// cashflowSuggestToken is a span of desc between separators, and whether it changes from row to row.
type cashflowSuggestToken struct {
	start, end int
	varies     bool
}

// cashflowSuggestTokens splits desc at whitespace and at every lone '*', which card descriptions use as a
// separator. A '*' beside another '*' is part of a masked run, so it stays inside its token.
func cashflowSuggestTokens(desc string) []cashflowSuggestToken {
	var tokens []cashflowSuggestToken
	start := -1
	for i, r := range desc {
		if cashflowSuggestSeparator(desc, i, r) {
			if start >= 0 {
				tokens = append(tokens, cashflowSuggestToken{start, i, cashflowSuggestVaries(desc[start:i])})
				start = -1
			}
		} else if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		tokens = append(tokens, cashflowSuggestToken{start, len(desc), cashflowSuggestVaries(desc[start:])})
	}
	return tokens
}

// cashflowSuggestSeparator reports whether the rune r at byte i of desc separates tokens.
func cashflowSuggestSeparator(desc string, i int, r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	return r == '*' && !(i > 0 && desc[i-1] == '*') && !(i+1 < len(desc) && desc[i+1] == '*')
}

// cashflowSuggestVaries reports a token that changes from row to row: it has a digit or a masked run of two '*'.
func cashflowSuggestVaries(token string) bool {
	return strings.Contains(token, "**") || strings.IndexFunc(token, unicode.IsDigit) >= 0
}
