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
)

// cashflowRuleMinRunes is the shortest match text a rule may have, counted after folding and trimming.
const cashflowRuleMinRunes = 3

// cashflowRuleBlock returns the reason the draft cannot take the row, or "" when it can. It reads the row, the
// draft's result, and the category kinds, so a request without text can still be answered. The create save
// refuses every row this reports. A typed text too short to match is not a reason; it is an invalid rule.
func cashflowRuleBlock(in cashflowInput, d CashflowRuleDraft, kinds map[string]string) string {
	if in.AccountType == accountTypeBank && cashflowIncomeSourceRow(in) {
		return cashflowBlockIncomeSource
	}
	if in.AccountType == accountTypeBank && cashflowOwnAccountRow(in) {
		return cashflowBlockOwnAccount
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

// cashflowSuggestWord is a whitespace-separated word of a description.
var cashflowSuggestWord = regexp.MustCompile(`\S+`)

// cashflowSuggestMatch is the text offered for a row when the owner has typed none. The description is split
// where words vary, and of the contiguous pieces left (at least 3 characters) it takes the one that matches the
// fewest rows of the same account type and direction; ties go to the longer piece, then the earlier one.
// With no such piece it is the whole description.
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
		return desc
	}
	return best
}

// cashflowSuggestPieces returns the runs of stable words, each a contiguous substring of desc with at least
// 3 characters. A run ends at the first word that varies (contains a digit or a mask).
func cashflowSuggestPieces(desc string) []string {
	var pieces []string
	runStart, runEnd := -1, -1
	flush := func() {
		if runStart >= 0 && cashflowFoldedRunes(desc[runStart:runEnd]) >= cashflowRuleMinRunes {
			pieces = append(pieces, desc[runStart:runEnd])
		}
		runStart, runEnd = -1, -1
	}
	for _, loc := range cashflowSuggestWord.FindAllStringIndex(desc, -1) {
		word := desc[loc[0]:loc[1]]
		if cashflowSuggestVaries(word) {
			flush()
			continue
		}
		if runStart < 0 {
			runStart = loc[0]
		}
		runEnd = loc[1]
	}
	flush()
	return pieces
}

// cashflowSuggestVaries reports a word that changes from row to row: a digit, or a masked run.
func cashflowSuggestVaries(word string) bool {
	return strings.ContainsRune(word, '*') || strings.IndexFunc(word, unicode.IsDigit) >= 0
}
