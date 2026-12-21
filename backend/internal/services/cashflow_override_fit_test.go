package services

import (
	"testing"
)

func ovrStrSet(v string) cashflowPatch[string] {
	return cashflowPatch[string]{Set: true, Value: v}
}

func ovrStrNull() cashflowPatch[string] {
	return cashflowPatch[string]{Set: true, Null: true}
}

func ovrIntSet(v int) cashflowPatch[int] {
	return cashflowPatch[int]{Set: true, Value: v}
}

func ovrIntNull() cashflowPatch[int] {
	return cashflowPatch[int]{Set: true, Null: true}
}

func ovrKindSet(v string) cashflowPatch[string] {
	return cashflowPatch[string]{Set: true, Value: v}
}

func ovrKindNull() cashflowPatch[string] {
	return cashflowPatch[string]{Set: true, Null: true}
}

func ovrInt(v int) *int        { return &v }
func ovrKind(v string) *string { return &v }

func ovrTestContext(naturalKind, mapped string) cashflowOverrideContext {
	return cashflowOverrideContext{
		NaturalKind:        naturalKind,
		MappedCategory:     mapped,
		SpendingCategories: map[string]bool{"Food": true, categoryUncategorized: true},
		IncomeCategories:   map[string]bool{"Salary": true},
	}
}

func TestCashflowApplyOverrideFields(t *testing.T) {
	tests := []struct {
		name    string
		cur     cashflowOverrideFields
		patch   cashflowOverridePatch
		ctx     cashflowOverrideContext
		want    cashflowOverrideFields
		wantErr error
	}{
		{
			name: "absent patch leaves fields unchanged",
			cur:  cashflowOverrideFields{Category: "Food", MonthOffset: ovrInt(1), Kind: ovrKind(kindSpending)},
			ctx:  ovrTestContext(kindSpending, ""),
			want: cashflowOverrideFields{Category: "Food", MonthOffset: ovrInt(1), Kind: ovrKind(kindSpending)},
		},
		{
			name:  "null clears category",
			cur:   cashflowOverrideFields{Category: "Food"},
			patch: cashflowOverridePatch{Category: ovrStrNull()},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:  "null clears kind",
			cur:   cashflowOverrideFields{Kind: ovrKind(kindIncome)},
			patch: cashflowOverridePatch{Kind: ovrKindNull()},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:  "null clears month offset",
			cur:   cashflowOverrideFields{MonthOffset: ovrInt(1)},
			patch: cashflowOverridePatch{MonthOffset: ovrIntNull()},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:  "month offset -1 accepted",
			patch: cashflowOverridePatch{MonthOffset: ovrIntSet(-1)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{MonthOffset: ovrInt(-1)},
		},
		{
			name:  "month offset 1 accepted",
			patch: cashflowOverridePatch{MonthOffset: ovrIntSet(1)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{MonthOffset: ovrInt(1)},
		},
		{
			name:  "month offset 0 stored as nil",
			patch: cashflowOverridePatch{MonthOffset: ovrIntSet(0)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:  "month offset 0 clears an existing offset",
			cur:   cashflowOverrideFields{MonthOffset: ovrInt(-1)},
			patch: cashflowOverridePatch{MonthOffset: ovrIntSet(0)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:    "month offset 2 rejected",
			patch:   cashflowOverridePatch{MonthOffset: ovrIntSet(2)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "month offset -2 rejected",
			patch:   cashflowOverridePatch{MonthOffset: ovrIntSet(-2)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "month offset 5 rejected",
			patch:   cashflowOverridePatch{MonthOffset: ovrIntSet(5)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "bad offset is reported before bad kind",
			patch:   cashflowOverridePatch{MonthOffset: ovrIntSet(9), Kind: ovrKindSet("transfer")},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "unknown kind rejected",
			patch:   cashflowOverridePatch{Kind: ovrKindSet("transfer")},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideKind,
		},
		{
			name:    "empty kind rejected",
			patch:   cashflowOverridePatch{Kind: ovrKindSet("")},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideKind,
		},
		{
			name:  "empty-string category clears",
			cur:   cashflowOverrideFields{Category: "Food"},
			patch: cashflowOverridePatch{Category: ovrStrSet("")},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:    "category on not-counted-yet row without kind rejected",
			patch:   cashflowOverridePatch{Category: ovrStrSet("Food")},
			ctx:     ovrTestContext("", ""),
			wantErr: errOverrideNeedsKind,
		},
		{
			name:  "category with spending kind on not-counted-yet row accepted",
			patch: cashflowOverridePatch{Category: ovrStrSet("Food"), Kind: ovrKindSet(kindSpending)},
			ctx:   ovrTestContext("", ""),
			want:  cashflowOverrideFields{Category: "Food", Kind: ovrKind(kindSpending)},
		},
		{
			name:    "kind move with category rejected",
			patch:   cashflowOverridePatch{Category: ovrStrSet("Food"), Kind: ovrKindSet(kindMove)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "kind move over existing category rejected",
			cur:     cashflowOverrideFields{Category: "Food"},
			patch:   cashflowOverridePatch{Kind: ovrKindSet(kindMove)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "kind move accepted when same patch clears category",
			cur:   cashflowOverrideFields{Category: "Food"},
			patch: cashflowOverridePatch{Category: ovrStrNull(), Kind: ovrKindSet(kindMove)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{Kind: ovrKind(kindMove)},
		},
		{
			name:    "kind investment_income with category rejected",
			patch:   cashflowOverridePatch{Category: ovrStrSet("Salary"), Kind: ovrKindSet(kindInvestmentIncome)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "spending kind with Uncategorized rejected",
			patch:   cashflowOverridePatch{Category: ovrStrSet(categoryUncategorized), Kind: ovrKindSet(kindSpending)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "spending kind with income category rejected",
			patch:   cashflowOverridePatch{Category: ovrStrSet("Salary"), Kind: ovrKindSet(kindSpending)},
			ctx:     ovrTestContext(kindIncome, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "income kind with Salary accepted",
			patch: cashflowOverridePatch{Category: ovrStrSet("Salary"), Kind: ovrKindSet(kindIncome)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{Category: "Salary", Kind: ovrKind(kindIncome)},
		},
		{
			name:    "income kind with spending category rejected",
			patch:   cashflowOverridePatch{Category: ovrStrSet("Food"), Kind: ovrKindSet(kindIncome)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "spending kind with cleared category falls back to spending mapping",
			patch: cashflowOverridePatch{Category: ovrStrNull(), Kind: ovrKindSet(kindSpending)},
			ctx:   ovrTestContext(kindIncome, "Food"),
			want:  cashflowOverrideFields{Kind: ovrKind(kindSpending)},
		},
		{
			name:    "spending kind with cleared category and generic transfer mapping rejected",
			patch:   cashflowOverridePatch{Category: ovrStrNull(), Kind: ovrKindSet(kindSpending)},
			ctx:     ovrTestContext(kindIncome, ""),
			wantErr: errOverrideNeedsCategory,
		},
		{
			name:    "spending kind with cleared category and income mapping rejected",
			patch:   cashflowOverridePatch{Category: ovrStrNull(), Kind: ovrKindSet(kindSpending)},
			ctx:     ovrTestContext(kindIncome, "Salary"),
			wantErr: errOverrideNeedsCategory,
		},
		{
			name:  "income kind with cleared category and income mapping accepted",
			patch: cashflowOverridePatch{Category: ovrStrNull(), Kind: ovrKindSet(kindIncome)},
			ctx:   ovrTestContext(kindSpending, "Salary"),
			want:  cashflowOverrideFields{Kind: ovrKind(kindIncome)},
		},
		{
			name:    "clearing category under existing spending kind on unmapped row rejected",
			cur:     cashflowOverrideFields{Category: "Food", Kind: ovrKind(kindSpending)},
			patch:   cashflowOverridePatch{Category: ovrStrNull()},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideNeedsCategory,
		},
		{
			name:  "natural spending row accepts spending category",
			patch: cashflowOverridePatch{Category: ovrStrSet("Food")},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{Category: "Food"},
		},
		{
			name:    "natural spending row rejects income category",
			patch:   cashflowOverridePatch{Category: ovrStrSet("Salary")},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "natural spending row rejects Uncategorized",
			patch:   cashflowOverridePatch{Category: ovrStrSet(categoryUncategorized)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "natural income row accepts income category",
			patch: cashflowOverridePatch{Category: ovrStrSet("Salary")},
			ctx:   ovrTestContext(kindIncome, ""),
			want:  cashflowOverrideFields{Category: "Salary"},
		},
		{
			name:    "natural income row rejects spending category",
			patch:   cashflowOverridePatch{Category: ovrStrSet("Food")},
			ctx:     ovrTestContext(kindIncome, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "natural move row rejects category",
			patch:   cashflowOverridePatch{Category: ovrStrSet("Food")},
			ctx:     ovrTestContext(kindMove, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "natural spending row clears category without kind override",
			cur:   cashflowOverrideFields{Category: "Food"},
			patch: cashflowOverridePatch{Category: ovrStrNull()},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cashflowApplyOverrideFields(tc.cur, tc.patch, tc.ctx)
			if err != tc.wantErr {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if !ovrFieldsEqual(got, tc.want) {
				t.Fatalf("fields = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func ovrFieldsEqual(a, b cashflowOverrideFields) bool {
	if a.Category != b.Category {
		return false
	}
	if (a.MonthOffset == nil) != (b.MonthOffset == nil) ||
		(a.MonthOffset != nil && *a.MonthOffset != *b.MonthOffset) {
		return false
	}
	if (a.Kind == nil) != (b.Kind == nil) || (a.Kind != nil && *a.Kind != *b.Kind) {
		return false
	}
	return true
}

func TestCashflowApplyOverrideFieldsErrorTextsHideInput(t *testing.T) {
	const secret = "zz-secret-input"
	errs := []error{
		errOverrideMonthOffset,
		errOverrideKind,
		errOverrideCategoryFit,
		errOverrideNeedsKind,
		errOverrideNeedsCategory,
	}
	for _, err := range errs {
		if msg := err.Error(); msg == "" || containsSubstring(msg, secret) {
			t.Fatalf("error text %q is empty or echoes input", msg)
		}
	}

	_, err := cashflowApplyOverrideFields(
		cashflowOverrideFields{},
		cashflowOverridePatch{Kind: ovrKindSet(secret)},
		ovrTestContext(kindSpending, ""),
	)
	if err == nil || containsSubstring(err.Error(), secret) {
		t.Fatalf("error %v must not echo the rejected kind", err)
	}
}

func containsSubstring(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
