package config

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"investments-portfolio-manager/backend/internal/textfold"
)

// RuleSource says where a rule was read from. Page-made rules also carry ids of the form r-<hex>.
type RuleSource int

const (
	RuleFromVariable RuleSource = iota
	RuleFromStore
)

// RuleMoveType is the kind of move a stored rule makes. It is stored beside the class it names.
type RuleMoveType string

const (
	MoveCardPayment RuleMoveType = "card_payment"
	MoveOwnTransfer RuleMoveType = "own_transfer"
	MoveInvestment  RuleMoveType = "investment"
)

// Classes a move type is stored with. The database package checks them against the seed.
const (
	ClassCardPayment        = "card_payment"
	ClassSamePersonTransfer = "same_person_transfer"
	ClassInvestmentMove     = "investment_move"
)

// RuleFields holds one rule's values from either source. An empty string is unset; the Has flags mark a key
// the variable wrote with an empty value, which is an error rather than an absent key.
type RuleFields struct {
	ID          string
	Match       string
	AccountType RuleAccountType
	Direction   RuleDirection
	Class       string
	Category    string
	MoveType    RuleMoveType
	DuplicateID bool

	HasDirection bool
	HasClass     bool
	HasCategory  bool
}

var storeIDPattern = regexp.MustCompile(`^r-[0-9a-f]+$`)

// CheckRuleFields returns a fixed problem text for the first invalid value, or "" when the values are valid.
// It needs no database; the db package checks class and category names and their effect against the seed.
// The order is the variable's historical order, so its first error does not change.
func CheckRuleFields(f RuleFields, src RuleSource) string {
	idOK := ruleIDPattern.MatchString(f.ID) || (src == RuleFromStore && storeIDPattern.MatchString(f.ID))
	if !idOK {
		return "id missing or invalid"
	}
	if f.DuplicateID {
		return "duplicate id"
	}
	if utf8.RuneCountInString(strings.TrimSpace(textfold.Fold(f.Match))) < ruleMinMatchRunes {
		return "match missing or under 3 characters"
	}
	if f.AccountType != RuleAccountBank && f.AccountType != RuleAccountCredit {
		return "account_type missing or invalid"
	}
	if (f.HasDirection || f.Direction != "") && f.Direction != RuleDirectionDebit && f.Direction != RuleDirectionCredit {
		return "invalid direction"
	}
	if f.HasClass && f.Class == "" {
		return "unknown class"
	}
	if f.HasCategory && f.Category == "" {
		return "unknown category"
	}
	if f.MoveType != "" {
		if problem := checkMoveType(f); problem != "" {
			return problem
		}
	}
	if f.Class == "" && f.Category == "" && f.MoveType == "" {
		return "no effect: set class or category"
	}
	return ""
}

// moveTypeClass returns the class a move type is stored with, or false for an unknown type.
func moveTypeClass(move RuleMoveType) (string, bool) {
	switch move {
	case MoveCardPayment:
		return ClassCardPayment, true
	case MoveOwnTransfer:
		return ClassSamePersonTransfer, true
	case MoveInvestment:
		return ClassInvestmentMove, true
	}
	return "", false
}

// checkMoveType requires a move type's class and no category, so a typed row always has the class its type names.
// Each class is also valid without a type, because imported rules store the class alone.
func checkMoveType(f RuleFields) string {
	class, ok := moveTypeClass(f.MoveType)
	if !ok {
		return "invalid move type"
	}
	if f.Class != class || f.Category != "" {
		return "move type does not match class"
	}
	return ""
}
