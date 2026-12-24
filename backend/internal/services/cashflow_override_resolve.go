package services

import "investments-portfolio-manager/backend/internal/config"

// cashflowOverrideState is the stored override of one row. Nil pointers and an
// empty category mean unset.
type cashflowOverrideState struct {
	Category    string
	MonthOffset *int
	Kind        *string
	Reviewed    *bool
	// Kept only while Kind is move; empty is an untyped move.
	MoveType config.RuleMoveType
}

const errOverrideReviewedNeedsKind cashflowOverrideError = "reviewed needs a kind"

// cashflowResolveOverride applies a patch to a row's stored override. It returns
// remove=true when nothing is left to store, so the row's override is deleted.
// A row that is not counted yet has no reviewed state until it has a kind.
func cashflowResolveOverride(cur cashflowOverrideState, p cashflowOverridePatch, ctx cashflowOverrideContext) (cashflowOverrideState, bool, error) {
	// The move type is checked first, so a move-type mistake is reported as such, not as a kind or category error.
	resultKind := copyPtr(cur.Kind)
	if p.Kind.Set {
		resultKind = nil
		if !p.Kind.Null {
			k := p.Kind.Value
			resultKind = &k
		}
	}
	var resultType config.RuleMoveType
	if cur.Kind != nil && *cur.Kind == kindMove && resultKind != nil && *resultKind == kindMove {
		resultType = cur.MoveType
	}
	if p.MoveType.Set {
		resultType = ""
		if !p.MoveType.Null {
			resultType = p.MoveType.Value
		}
	}
	if err := cashflowCheckMoveType(p, resultKind, resultType, ctx); err != nil {
		return cashflowOverrideState{}, false, err
	}

	fields, err := cashflowApplyOverrideFields(cashflowOverrideFields{
		Category:    cur.Category,
		MonthOffset: copyPtr(cur.MonthOffset),
		Kind:        copyPtr(cur.Kind),
	}, p, ctx)
	if err != nil {
		return cashflowOverrideState{}, false, err
	}
	// Marking a row reviewed drops a stored category its resulting kind does not take, so the
	// row can leave the queue. The kind and the month offset stay. Dropping a category that
	// exists must not leave the row to a rule, which would silently replace what the owner typed.
	if p.Reviewed.Set && !p.Reviewed.Null && p.Reviewed.Value && cashflowStoredCategoryUnfit(fields, ctx) {
		if fields.Kind == nil && ctx.RuleDecides {
			return cashflowOverrideState{}, false, errOverrideReviewedNeedsKind
		}
		fields.Category = ""
		if fields.Kind != nil {
			if err := cashflowKindNeedsCategory(*fields.Kind, ctx); err != nil {
				return cashflowOverrideState{}, false, err
			}
		}
	}

	notCounted := ctx.NaturalKind == ""
	noKind := fields.Kind == nil
	// A row with no kind that is not counted can't be marked reviewed, unless it is in a currency the page
	// does not convert (its missing amount is final).
	unkinded := notCounted && noKind && !ctx.NoAmountReviewable
	res := cashflowOverrideState{
		Category:    fields.Category,
		MonthOffset: fields.MonthOffset,
		Kind:        fields.Kind,
		Reviewed:    copyPtr(cur.Reviewed),
	}
	// Only a move keeps a type, so a stale type under another kind is never carried.
	if fields.Kind != nil && *fields.Kind == kindMove {
		res.MoveType = resultType
	}

	if p.Reviewed.Set {
		switch {
		case p.Reviewed.Null || !p.Reviewed.Value:
			// false is never stored: un-reviewing removes the flag.
			res.Reviewed = nil
		case unkinded:
			return cashflowOverrideState{}, false, errOverrideReviewedNeedsKind
		default:
			res.Reviewed = reviewedMark()
		}
	} else if writeSetsField(p) && !unkinded {
		res.Reviewed = reviewedMark()
	}

	// A dollar row waiting for its amount never carries a reviewed mark, whatever its kind or stored mark.
	if unkinded || (ctx.NoAmount && !ctx.NoAmountReviewable) {
		res.Reviewed = nil
	}

	remove := res.Category == "" && res.MonthOffset == nil && res.Kind == nil && res.Reviewed == nil
	return res, remove, nil
}

// cashflowStoredCategoryUnfit reports a seed-known category that the row's resulting kind does not
// take. A category no seed kind knows is left alone, as the review queue leaves it.
func cashflowStoredCategoryUnfit(fields cashflowOverrideFields, ctx cashflowOverrideContext) bool {
	category := fields.Category
	if category == "" || (!ctx.SpendingCategories[category] && !ctx.IncomeCategories[category]) {
		return false
	}
	kind := ctx.NaturalKind
	if fields.Kind != nil {
		kind = *fields.Kind
	}
	switch kind {
	case kindSpending:
		return !ctx.SpendingCategories[category]
	case kindIncome:
		return !ctx.IncomeCategories[category]
	}
	return true
}

// writeSetsField reports whether the patch sets a value. Clearing a field is not an edit that implies reviewed; the row stays in the queue.
func writeSetsField(p cashflowOverridePatch) bool {
	return (p.Category.Set && !p.Category.Null && p.Category.Value != "") ||
		(p.MonthOffset.Set && !p.MonthOffset.Null && p.MonthOffset.Value != 0) ||
		(p.Kind.Set && !p.Kind.Null) ||
		(p.MoveType.Set && !p.MoveType.Null)
}

func reviewedMark() *bool {
	v := true
	return &v
}

func copyPtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
