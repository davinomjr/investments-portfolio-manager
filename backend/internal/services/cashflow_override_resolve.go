package services

// cashflowOverrideState is the stored override of one row. Nil pointers and an
// empty category mean unset.
type cashflowOverrideState struct {
	Category    string
	MonthOffset *int
	Kind        *string
	Reviewed    *bool
}

const errOverrideReviewedNeedsKind cashflowOverrideError = "reviewed needs a kind"

// cashflowResolveOverride applies a patch to a row's stored override. It returns
// remove=true when nothing is left to store, so the row's override is deleted.
// A row that is not counted yet has no reviewed state until it has a kind.
func cashflowResolveOverride(cur cashflowOverrideState, p cashflowOverridePatch, ctx cashflowOverrideContext) (cashflowOverrideState, bool, error) {
	fields, err := cashflowApplyOverrideFields(cashflowOverrideFields{
		Category:    cur.Category,
		MonthOffset: copyIntPtr(cur.MonthOffset),
		Kind:        copyStringPtr(cur.Kind),
	}, p, ctx)
	if err != nil {
		return cashflowOverrideState{}, false, err
	}

	notCounted := ctx.NaturalKind == ""
	noKind := fields.Kind == nil
	res := cashflowOverrideState{
		Category:    fields.Category,
		MonthOffset: fields.MonthOffset,
		Kind:        fields.Kind,
		Reviewed:    copyBoolPtr(cur.Reviewed),
	}

	if p.Reviewed.Set {
		switch {
		case p.Reviewed.Null || !p.Reviewed.Value:
			// false is never stored: un-reviewing removes the flag.
			res.Reviewed = nil
		case notCounted && noKind:
			return cashflowOverrideState{}, false, errOverrideReviewedNeedsKind
		default:
			res.Reviewed = ovrBoolTrue()
		}
	} else if writeSetsField(p) && !(notCounted && noKind) {
		res.Reviewed = ovrBoolTrue()
	}

	if notCounted && noKind {
		res.Reviewed = nil
	}

	remove := res.Category == "" && res.MonthOffset == nil && res.Kind == nil && res.Reviewed == nil
	return res, remove, nil
}

// writeSetsField reports whether the patch sets a value. Clearing (null, an empty
// category, offset 0) does not count.
func writeSetsField(p cashflowOverridePatch) bool {
	return (p.Category.Set && !p.Category.Null && p.Category.Value != "") ||
		(p.MonthOffset.Set && !p.MonthOffset.Null && p.MonthOffset.Value != 0) ||
		(p.Kind.Set && !p.Kind.Null && p.Kind.Value != "")
}

func ovrBoolTrue() *bool {
	v := true
	return &v
}

func copyIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
