package config

import "testing"

func fakeFields() RuleFields {
	return RuleFields{
		ID:          "issuer_c_1",
		Match:       "FAKE TX: needle",
		AccountType: RuleAccountBank,
		Direction:   RuleDirectionDebit,
		Class:       ClassCardPayment,
	}
}

func TestCheckRuleFieldsAcceptsShapes(t *testing.T) {
	tests := []struct {
		name   string
		src    RuleSource
		mutate func(*RuleFields)
	}{
		{name: "variable imported id", src: RuleFromVariable, mutate: func(f *RuleFields) {}},
		{name: "store page id", src: RuleFromStore, mutate: func(f *RuleFields) { f.ID = "r-0a1b" }},
		{name: "store unset direction", src: RuleFromStore, mutate: func(f *RuleFields) { f.Direction = "" }},
		{name: "category only", src: RuleFromStore, mutate: func(f *RuleFields) { f.Class = ""; f.Category = "Groceries" }},
		{name: "credit direction", src: RuleFromStore, mutate: func(f *RuleFields) { f.Direction = RuleDirectionCredit }},
		{name: "bare own transfer class", src: RuleFromVariable, mutate: func(f *RuleFields) { f.Class = ClassSamePersonTransfer }},
		{name: "bare investment class", src: RuleFromVariable, mutate: func(f *RuleFields) { f.Class = ClassInvestmentMove }},
		{name: "card payment move", src: RuleFromStore, mutate: func(f *RuleFields) { f.MoveType = MoveCardPayment }},
		{name: "card payment move on card credit", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.AccountType = RuleAccountCredit
			f.Direction = RuleDirectionCredit
			f.MoveType = MoveCardPayment
		}},
		{name: "own transfer move", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = ClassSamePersonTransfer
			f.MoveType = MoveOwnTransfer
		}},
		{name: "investment move", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = ClassInvestmentMove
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
		{name: "page id from variable", src: RuleFromVariable, mutate: func(f *RuleFields) { f.ID = "r-0a1b" }, problem: "id missing or invalid"},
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
			f.Class = ClassSamePersonTransfer
			f.MoveType = MoveCardPayment
		}, problem: "move type does not match class"},
		{name: "card payment move with no class", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = ""
			f.MoveType = MoveCardPayment
		}, problem: "move type does not match class"},
		{name: "own transfer move with card class", src: RuleFromStore, mutate: func(f *RuleFields) { f.MoveType = MoveOwnTransfer }, problem: "move type does not match class"},
		{name: "investment move with empty class", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = ""
			f.MoveType = MoveInvestment
		}, problem: "move type does not match class"},
		{name: "investment move with spending class", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = "spending"
			f.MoveType = MoveInvestment
		}, problem: "move type does not match class"},
		{name: "move type with a category", src: RuleFromStore, mutate: func(f *RuleFields) {
			f.Class = ClassInvestmentMove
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

// A typed row always has its type's class and no category, whatever the other fields hold.
// Every problem is one of the fixed texts, so no rule value can appear in an error.
func FuzzCheckRuleFieldsMoveAndFixedProblems(f *testing.F) {
	f.Add("FAKE TX: needle", "r-0a1b", "BANK", "debit", ClassCardPayment, "", "card_payment", true, true, true, false)
	f.Add("FAKE TX: needle", "r-0a1b", "BANK", "", ClassSamePersonTransfer, "", "own_transfer", true, true, true, false)
	f.Add("FAKE TX: needle", "r-0a1b", "BANK", "", ClassInvestmentMove, "", "investment", true, true, true, false)
	f.Add("FAKE TX: needle", "r-0a1b", "BANK", "", "", "", "investment", true, true, true, false)
	f.Add("ab", "r-zz", "NOPE", "both", "", "Groceries", "transfer", true, true, true, true)
	fixed := map[string]bool{
		"": true, "id missing or invalid": true, "duplicate id": true,
		"match missing or under 3 characters": true, "account_type missing or invalid": true,
		"invalid direction": true, "unknown class": true, "unknown category": true,
		"invalid move type": true, "move type does not match class": true,
		"no effect: set class or category": true,
	}
	f.Fuzz(func(t *testing.T, match, id, account, direction, class, category, move string, hasDirection, hasClass, hasCategory, duplicate bool) {
		fields := RuleFields{
			ID: id, Match: match, AccountType: RuleAccountType(account), Direction: RuleDirection(direction),
			Class: class, Category: category, MoveType: RuleMoveType(move),
			HasDirection: hasDirection, HasClass: hasClass, HasCategory: hasCategory, DuplicateID: duplicate,
		}
		for _, src := range []RuleSource{RuleFromVariable, RuleFromStore} {
			problem := CheckRuleFields(fields, src)
			if !fixed[problem] {
				t.Fatalf("problem %q is not a fixed text", problem)
			}
			if problem != "" || fields.MoveType == "" {
				continue
			}
			want, ok := moveTypeClass(fields.MoveType)
			if !ok || fields.Class != want || fields.Category != "" {
				t.Fatalf("accepted move type %q with class %q and category %q", fields.MoveType, fields.Class, fields.Category)
			}
		}
	})
}
