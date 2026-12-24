package services

import "investments-portfolio-manager/backend/internal/config"

// cashflowPatch is one optional field of a request: Set means the field was
// present, Null means it was present as null (clear it).
type cashflowPatch[T any] struct {
	Set   bool
	Null  bool
	Value T
}

type cashflowOverridePatch struct {
	Category    cashflowPatch[string]
	NewCategory cashflowPatch[string]
	MonthOffset cashflowPatch[int]
	Kind        cashflowPatch[string]
	Reviewed    cashflowPatch[bool]
	MoveType    cashflowPatch[config.RuleMoveType]
}

// cashflowOverrideContext describes the row the override applies to.
// NaturalKind is the row's classification with both the kind override and the
// committed hold-out removed: spending, income, move, investment_income, or ""
// when not counted yet. MappedCategory is the cashflowCategoryFor fallback: the
// owner category only for spending and income seed classes, otherwise "".
type cashflowOverrideContext struct {
	NaturalKind    string
	MappedCategory string
	// KindCategory is the category the classifier shows under an explicit spending or income
	// kind with no owner category. Kind rows take no rule, so it is the seed mapping.
	KindCategory string
	// RuleDecides reports that a rule would decide the row once its kind and category are cleared.
	RuleDecides bool
	// NoAmount is set for a row with no amount in reais, which takes no kind.
	NoAmount bool
	// NoAmountReviewable is set for such a row in a currency the page does not convert, the only kind
	// of row with no amount that may be marked reviewed.
	NoAmountReviewable bool
	SpendingCategories map[string]bool
	IncomeCategories   map[string]bool
	// MoveTypes are the move types the row takes; CardPurchase allows an untyped move.
	MoveTypes    []config.RuleMoveType
	CardPurchase bool
}

// cashflowOverrideFields holds the stored override values. A nil pointer means unset.
type cashflowOverrideFields struct {
	Category    string
	MonthOffset *int
	Kind        *string
}

type cashflowOverrideError string

func (e cashflowOverrideError) Error() string { return string(e) }

const (
	errOverrideMonthOffset   cashflowOverrideError = "invalid month_offset"
	errOverrideKind          cashflowOverrideError = "invalid kind"
	errOverrideCategoryFit   cashflowOverrideError = "category does not fit the kind"
	errOverrideNeedsKind     cashflowOverrideError = "category needs a kind"
	errOverrideNeedsCategory cashflowOverrideError = "kind needs a category"
)

// cashflowApplyOverrideFields applies a patch to the current override and
// validates the result. The result is validated as a whole, so a patch cannot
// leave a category that no longer fits the kind, nor a kind without its category.
func cashflowApplyOverrideFields(cur cashflowOverrideFields, p cashflowOverridePatch, ctx cashflowOverrideContext) (cashflowOverrideFields, error) {
	out := cur

	if p.MonthOffset.Set {
		switch {
		case p.MonthOffset.Null:
			out.MonthOffset = nil
		case p.MonthOffset.Value < -1 || p.MonthOffset.Value > 1:
			return cashflowOverrideFields{}, errOverrideMonthOffset
		case p.MonthOffset.Value == 0:
			out.MonthOffset = nil
		default:
			v := p.MonthOffset.Value
			out.MonthOffset = &v
		}
	}

	if p.Kind.Set {
		if p.Kind.Null {
			out.Kind = nil
		} else {
			switch p.Kind.Value {
			case kindSpending, kindIncome, kindMove, kindInvestmentIncome:
			default:
				return cashflowOverrideFields{}, errOverrideKind
			}
			k := p.Kind.Value
			out.Kind = &k
		}
	}

	// A patch that touches neither category nor kind keeps the stored pair as is,
	// so a stale stored category does not block an unrelated edit.
	if !p.Category.Set && !p.Kind.Set {
		return out, nil
	}

	if p.Category.Set {
		if p.Category.Null {
			out.Category = ""
		} else {
			out.Category = p.Category.Value
		}
	}

	kindInEffect := ctx.NaturalKind
	if out.Kind != nil {
		kindInEffect = *out.Kind
	}

	if out.Category != "" {
		if kindInEffect == "" {
			return cashflowOverrideFields{}, errOverrideNeedsKind
		}
		switch kindInEffect {
		case kindSpending:
			// Uncategorized is the fallback for unclassified spending, not a choice.
			if out.Category == categoryUncategorized || !ctx.SpendingCategories[out.Category] {
				return cashflowOverrideFields{}, errOverrideCategoryFit
			}
		case kindIncome:
			if !ctx.IncomeCategories[out.Category] {
				return cashflowOverrideFields{}, errOverrideCategoryFit
			}
		default:
			// move and investment_income rows have no category to choose.
			return cashflowOverrideFields{}, errOverrideCategoryFit
		}
	}

	if out.Kind != nil && out.Category == "" {
		if err := cashflowKindNeedsCategory(*out.Kind, ctx); err != nil {
			return cashflowOverrideFields{}, err
		}
	}

	return out, nil
}

// cashflowKindNeedsCategory checks an explicit spending or income kind with no category. The kind
// must match the mapped category the validation context gives, so the category the form offers
// is one the classifier shows under that kind. Other kinds need no category.
func cashflowKindNeedsCategory(kind string, ctx cashflowOverrideContext) error {
	switch kind {
	case kindSpending:
		if ctx.MappedCategory == "" || !ctx.SpendingCategories[ctx.MappedCategory] || ctx.KindCategory != ctx.MappedCategory {
			return errOverrideNeedsCategory
		}
	case kindIncome:
		if ctx.MappedCategory == "" || !ctx.IncomeCategories[ctx.MappedCategory] || ctx.KindCategory != ctx.MappedCategory {
			return errOverrideNeedsCategory
		}
	}
	return nil
}
