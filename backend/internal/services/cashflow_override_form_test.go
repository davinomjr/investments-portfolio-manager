package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// Fake data only. formOffered mirrors the form's category options: spending or income by
// kind, a natural choice follows the row's natural kind, and move or investment income take none.
var (
	formSpendingCats = []string{"fake-form-spend-a", "fake-form-spend-b"}
	formIncomeCats   = []string{"fake-form-income-a"}
)

const formNaturalChoice = ""

func formOffered(choice, natural string) []string {
	resolved := choice
	if choice == formNaturalChoice {
		resolved = natural
	}
	switch resolved {
	case kindSpending:
		return formSpendingCats
	case kindIncome:
		return formIncomeCats
	}
	return nil
}

// formKindPatch is the kind field of a form submit: the chosen kind, or null for natural.
func formKindPatch(choice string) cashflowPatch[string] {
	if choice == formNaturalChoice {
		return cashflowPatch[string]{Set: true, Null: true}
	}
	return cashflowPatch[string]{Set: true, Value: choice}
}

func formCategoryPatch(category string) cashflowPatch[string] {
	return cashflowPatch[string]{Set: true, Value: category}
}

// formTypePatch sends the type a Move choice needs; the bank row takes investment.
func formTypePatch(kind string) cashflowPatch[config.RuleMoveType] {
	if kind != kindMove {
		return cashflowPatch[config.RuleMoveType]{}
	}
	return cashflowPatch[config.RuleMoveType]{Set: true, Value: config.MoveInvestment}
}

func formStoredKind(k string) *string {
	if k == formNaturalChoice {
		return nil
	}
	return &k
}

func TestCashflowOverrideFormOffersAreAccepted(t *testing.T) {
	naturals := []string{kindSpending, kindIncome, kindMove, kindInvestmentIncome, ""}
	choices := []string{formNaturalChoice, kindSpending, kindIncome, kindMove, kindInvestmentIncome}

	for _, natural := range naturals {
		ctx := cashflowOverrideContext{
			NaturalKind:        natural,
			SpendingCategories: map[string]bool{formSpendingCats[0]: true, formSpendingCats[1]: true},
			IncomeCategories:   map[string]bool{formIncomeCats[0]: true},
			MoveTypes:          cashflowMoveTypesFor(accountTypeBank, txTypeDebit),
		}
		stored := []cashflowOverrideState{{}}
		for _, k := range choices[1:] {
			stored = append(stored, cashflowOverrideState{Kind: formStoredKind(k)})
		}
		for _, c := range append(append([]string{}, formSpendingCats...), formIncomeCats...) {
			stored = append(stored, cashflowOverrideState{Category: c, Kind: formStoredKind(formNaturalChoice)})
		}
		stored = append(stored,
			cashflowOverrideState{Category: formSpendingCats[0], Kind: formStoredKind(kindSpending)},
			cashflowOverrideState{Category: formIncomeCats[0], Kind: formStoredKind(kindIncome)},
		)

		var valid []cashflowOverrideState
		for _, cur := range stored {
			// Only states the backend accepts under this natural kind are stored states.
			if _, _, err := cashflowResolveOverride(cashflowOverrideState{}, cashflowOverridePatch{
				Category: formCategoryPatch(cur.Category),
				Kind:     formKindPatch(derefKind(cur.Kind)),
				MoveType: formTypePatch(derefKind(cur.Kind)),
			}, ctx); err == nil {
				valid = append(valid, cur)
			}
		}
		if len(valid) == 0 {
			t.Fatalf("natural %q: no stored state is valid, the table is wrong", natural)
		}

		for _, cur := range valid {
			effective := natural
			if cur.Kind != nil {
				effective = *cur.Kind
			}

			// A kind change sends the kind and the chosen category.
			for _, choice := range choices {
				for _, c := range formOffered(choice, natural) {
					p := cashflowOverridePatch{Kind: formKindPatch(choice), Category: formCategoryPatch(c), MoveType: formTypePatch(choice)}
					if _, _, err := cashflowResolveOverride(cur, p, ctx); err != nil {
						t.Errorf("natural %q, stored %+v: kind %q category %q rejected: %v", natural, cur, choice, c, err)
					}
				}
				if len(formOffered(choice, natural)) == 0 {
					p := cashflowOverridePatch{Kind: formKindPatch(choice), Category: cashflowPatch[string]{Set: true, Null: true}, MoveType: formTypePatch(choice)}
					if _, _, err := cashflowResolveOverride(cur, p, ctx); err != nil {
						t.Errorf("natural %q, stored %+v: kind %q with cleared category rejected: %v", natural, cur, choice, err)
					}
				}
			}

			// A category-only submit fits the kind in effect: the stored one, else natural.
			for _, c := range formOffered(formNaturalChoice, effective) {
				p := cashflowOverridePatch{Category: formCategoryPatch(c)}
				if _, _, err := cashflowResolveOverride(cur, p, ctx); err != nil {
					t.Errorf("natural %q, stored %+v: category %q rejected: %v", natural, cur, c, err)
				}
			}
		}
	}
}

func derefKind(k *string) string {
	if k == nil {
		return formNaturalChoice
	}
	return *k
}
