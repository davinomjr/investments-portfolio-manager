package config

import "testing"

func fakeFields() RuleFields {
	return RuleFields{
		ID:          "issuer_c_1",
		Match:       "FAKE TX: needle",
		AccountType: "BANK",
		Direction:   "debit",
		Class:       "card_payment",
	}
}

func TestCheckRuleFieldsAcceptsShapes(t *testing.T) {
	tests := []struct {
		name   string
		src    RuleSource
		mutate func(*RuleFields)
	}{
		{name: "variable imported id", src: RuleFromVariable, mutate: func(f *RuleFields) { f.ID = "issuer_c_1" }},
		{name: "store page id", src: RuleFromStore, mutate: func(f *RuleFields) { f.ID = "r-0a1b" }},
		{name: "store unset direction", src: RuleFromStore, mutate: func(f *RuleFields) { f.Direction = "" }},
		{name: "category only", src: RuleFromStore, mutate: func(f *RuleFields) { f.Class = ""; f.Category = "Groceries" }},
		{name: "credit direction", src: RuleFromStore, mutate: func(f *RuleFields) { f.Direction = "credit" }},
		{name: "card payment move on bank", src: RuleFromStore, mutate: func(f *RuleFields) { f.MoveType = MoveCardPayment }},
		{name: "card payment move on card credit", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.AccountType = "CREDIT"
			f.Direction = "credit"
			f.MoveType = MoveCardPayment
		}},
		{name: "own transfer move", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = "same_person_transfer"
			f.MoveType = MoveOwnTransfer
		}},
		{name: "investment move with no class", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = ""
			f.MoveType = MoveInvestment
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := fakeFields()
			tt.mutate(&f)
			if problem := CheckRuleFields(f, tt.src); problem != "" {
				t.Fatalf("problem = %q, want none", problem)
			}
		})
	}
}

func TestCheckRuleFieldsRefusesInvalidValues(t *testing.T) {
	tests := []struct {
		name    string
		src     RuleSource
		mutate  func(*RuleFields)
		problem string
	}{
		{name: "empty id", src: RuleFromVariable, mutate: func(f *RuleFields) { f.ID = "" }, problem: "id missing or invalid"},
		{name: "hyphen id from variable", src: RuleFromVariable, mutate: func(f *RuleFields) { f.ID = "r-0a1b" }, problem: "id missing or invalid"},
		{name: "page id with upper hex", src: RuleFromStore, mutate: func(f *RuleFields) { f.ID = "r-0A1B" }, problem: "id missing or invalid"},
		{name: "page id with no hex", src: RuleFromStore, mutate: func(f *RuleFields) { f.ID = "r-" }, problem: "id missing or invalid"},
		{name: "other hyphen id from store", src: RuleFromStore, mutate: func(f *RuleFields) { f.ID = "a-b" }, problem: "id missing or invalid"},
		{name: "duplicate id", src: RuleFromStore, mutate: func(f *RuleFields) { f.DuplicateID = true }, problem: "duplicate id"},
		{name: "empty match", src: RuleFromStore, mutate: func(f *RuleFields) { f.Match = "" }, problem: "match missing or under 3 characters"},
		{name: "blank match", src: RuleFromStore, mutate: func(f *RuleFields) { f.Match = "   " }, problem: "match missing or under 3 characters"},
		{name: "match two characters", src: RuleFromStore, mutate: func(f *RuleFields) { f.Match = "ab" }, problem: "match missing or under 3 characters"},
		{name: "account type unset", src: RuleFromStore, mutate: func(f *RuleFields) { f.AccountType = "" }, problem: "account_type missing or invalid"},
		{name: "account type lower case", src: RuleFromStore, mutate: func(f *RuleFields) { f.AccountType = "bank" }, problem: "account_type missing or invalid"},
		{name: "direction unknown", src: RuleFromStore, mutate: func(f *RuleFields) { f.Direction = "both" }, problem: "invalid direction"},
		{name: "direction present but empty", src: RuleFromVariable, mutate: func(f *RuleFields) { f.Direction = ""; f.HasDirection = true }, problem: "invalid direction"},
		{name: "class present but empty", src: RuleFromVariable, mutate: func(f *RuleFields) { f.Class = ""; f.HasClass = true }, problem: "unknown class"},
		{name: "category present but empty", src: RuleFromVariable, mutate: func(f *RuleFields) { f.HasCategory = true; f.Category = "" }, problem: "unknown category"},
		{name: "move type unknown", src: RuleFromStore, mutate: func(f *RuleFields) { f.MoveType = "transfer" }, problem: "invalid move type"},
		{name: "card payment move with other class", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = "same_person_transfer"
			f.MoveType = MoveCardPayment
		}, problem: "move type does not match class"},
		{name: "card payment move with no class", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = ""
			f.MoveType = MoveCardPayment
		}, problem: "move type does not match class"},
		{name: "own transfer move with card class", src: RuleFromStore, mutate: func(f *RuleFields) { f.MoveType = MoveOwnTransfer }, problem: "move type does not match class"},
		{name: "investment move with a class", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = "investment_move"
			f.MoveType = MoveInvestment
		}, problem: "move type does not match class"},
		{name: "move type with a category", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = ""
			f.Category = "Groceries"
			f.MoveType = MoveInvestment
		}, problem: "move type does not match class"},
		{name: "no effect", src: RuleFromStore, mutate: func(f *RuleFields) { f.Class = "" }, problem: "no effect: set class or category"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := fakeFields()
			tt.mutate(&f)
			if got := CheckRuleFields(f, tt.src); got != tt.problem {
				t.Fatalf("problem = %q, want %q", got, tt.problem)
			}
		})
	}
}

// Every problem is one of the fixed texts, so no rule value can appear in an error.
func FuzzCheckRuleFieldsFixedProblems(f *testing.F) {
	f.Add("FAKE TX: needle", "fakeneedle", "BANK", "debit", "card_payment", "", "")
	f.Add("ab", "r-zz", "NOPE", "both", "", "Groceries", "transfer")
	fixed := map[string]bool{
		"": true, "id missing or invalid": true, "duplicate id": true,
		"match missing or under 3 characters": true, "account_type missing or invalid": true,
		"invalid direction": true, "unknown class": true, "unknown category": true,
		"invalid move type": true, "move type does not match class": true,
		"no effect: set class or category": true,
	}
	f.Fuzz(func(t *testing.T, match, id, account, direction, class, category, move string) {
		fields := RuleFields{
			ID: id, Match: match, AccountType: account, Direction: direction,
			Class: class, Category: category, MoveType: move,
			HasDirection: true, HasClass: true, HasCategory: true,
		}
		for _, src := range []RuleSource{RuleFromVariable, RuleFromStore} {
			if problem := CheckRuleFields(fields, src); !fixed[problem] {
				t.Fatalf("problem %q is not a fixed text", problem)
			}
		}
	})
}
