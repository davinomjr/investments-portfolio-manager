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

// Move types a stored rule may carry. Each one is stored beside the class it names, or with no class for investment.
const (
	MoveCardPayment = "card_payment"
	MoveOwnTransfer = "own_transfer"
	MoveInvestment  = "investment"
)

// RuleFields holds one rule's values from either source. An empty string is unset; the Has flags mark a key
// the variable wrote with an empty value, which is an error rather than an absent key.
type RuleFields struct {
	ID          string
	Match       string
	AccountType string
	Direction   string
	Class       string
	Category    string
	MoveType    string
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
	if f.AccountType != string(RuleAccountBank) && f.AccountType != string(RuleAccountCredit) {
		return "account_type missing or invalid"
	}
	if (f.HasDirection || f.Direction != "") && f.Direction != string(RuleDirectionDebit) && f.Direction != string(RuleDirectionCredit) {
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

// checkMoveType requires the class a move type stands for, and no category, so one rule has one meaning.
func checkMoveType(f RuleFields) string {
	var class string
	switch f.MoveType {
	case MoveCardPayment:
		class = "card_payment"
	case MoveOwnTransfer:
		class = "same_person_transfer"
	case MoveInvestment:
		class = ""
	default:
		return "invalid move type"
	}
	if f.Class != class || f.Category != "" {
		return "move type does not match class"
	}
	return ""
}
