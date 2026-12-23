package services

import (
	"strings"
	"testing"
)

const (
	testCatFood      = "Food"
	testCatSalary    = "Salary"
	testCatStale     = "Retired"
	testCatFake      = "FAKECATVALUE"
	testKindTransfer = "transfer"
)

func ovrSet[T any](v T) cashflowPatch[T] { return cashflowPatch[T]{Set: true, Value: v} }

func ovrNull[T any]() cashflowPatch[T] { return cashflowPatch[T]{Set: true, Null: true} }

func ovrPtr[T any](v T) *T { return &v }

func ovrTestContext(naturalKind, mapped string) cashflowOverrideContext {
	return cashflowOverrideContext{
		NaturalKind:        naturalKind,
		MappedCategory:     mapped,
		KindCategory:       mapped,
		SpendingCategories: map[string]bool{testCatFood: true, categoryUncategorized: true},
		IncomeCategories:   map[string]bool{testCatSalary: true},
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
			cur:  cashflowOverrideFields{Category: testCatFood, MonthOffset: ovrPtr(1), Kind: ovrPtr(kindSpending)},
			ctx:  ovrTestContext(kindSpending, ""),
			want: cashflowOverrideFields{Category: testCatFood, MonthOffset: ovrPtr(1), Kind: ovrPtr(kindSpending)},
		},
		{
			name:  "null clears category",
			cur:   cashflowOverrideFields{Category: testCatFood},
			patch: cashflowOverridePatch{Category: ovrNull[string]()},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:  "null clears kind",
			cur:   cashflowOverrideFields{Kind: ovrPtr(kindIncome)},
			patch: cashflowOverridePatch{Kind: ovrNull[string]()},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:  "null clears month offset",
			cur:   cashflowOverrideFields{MonthOffset: ovrPtr(1)},
			patch: cashflowOverridePatch{MonthOffset: ovrNull[int]()},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:  "month offset -1 accepted",
			patch: cashflowOverridePatch{MonthOffset: ovrSet(-1)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{MonthOffset: ovrPtr(-1)},
		},
		{
			name:  "month offset 1 accepted",
			patch: cashflowOverridePatch{MonthOffset: ovrSet(1)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{MonthOffset: ovrPtr(1)},
		},
		{
			name:  "month offset 0 stored as nil",
			patch: cashflowOverridePatch{MonthOffset: ovrSet(0)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:  "month offset 0 clears an existing offset",
			cur:   cashflowOverrideFields{MonthOffset: ovrPtr(-1)},
			patch: cashflowOverridePatch{MonthOffset: ovrSet(0)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:    "month offset 2 rejected",
			patch:   cashflowOverridePatch{MonthOffset: ovrSet(2)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "month offset -2 rejected",
			patch:   cashflowOverridePatch{MonthOffset: ovrSet(-2)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "month offset 5 rejected",
			patch:   cashflowOverridePatch{MonthOffset: ovrSet(5)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "bad offset is reported before bad kind",
			patch:   cashflowOverridePatch{MonthOffset: ovrSet(9), Kind: ovrSet(testKindTransfer)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "unknown kind rejected",
			patch:   cashflowOverridePatch{Kind: ovrSet(testKindTransfer)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideKind,
		},
		{
			name:    "empty kind rejected",
			patch:   cashflowOverridePatch{Kind: ovrSet("")},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideKind,
		},
		{
			name:  "empty-string category clears",
			cur:   cashflowOverrideFields{Category: testCatFood},
			patch: cashflowOverridePatch{Category: ovrSet("")},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:    "category on not-counted-yet row without kind rejected",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatFood)},
			ctx:     ovrTestContext("", ""),
			wantErr: errOverrideNeedsKind,
		},
		{
			name:  "category with spending kind on not-counted-yet row accepted",
			patch: cashflowOverridePatch{Category: ovrSet(testCatFood), Kind: ovrSet(kindSpending)},
			ctx:   ovrTestContext("", ""),
			want:  cashflowOverrideFields{Category: testCatFood, Kind: ovrPtr(kindSpending)},
		},
		{
			name:  "committed-shaped spending row accepts spending category override",
			patch: cashflowOverridePatch{Category: ovrSet(testCatFood)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{Category: testCatFood},
		},
		{
			name:    "kind move with category rejected",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatFood), Kind: ovrSet(kindMove)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "kind move over existing category rejected",
			cur:     cashflowOverrideFields{Category: testCatFood},
			patch:   cashflowOverridePatch{Kind: ovrSet(kindMove)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "kind move accepted when same patch clears category",
			cur:   cashflowOverrideFields{Category: testCatFood},
			patch: cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrSet(kindMove)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{Kind: ovrPtr(kindMove)},
		},
		{
			name:    "kind investment_income with category rejected",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatSalary), Kind: ovrSet(kindInvestmentIncome)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "spending kind with Uncategorized rejected",
			patch:   cashflowOverridePatch{Category: ovrSet(categoryUncategorized), Kind: ovrSet(kindSpending)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "spending kind with income category rejected",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatSalary), Kind: ovrSet(kindSpending)},
			ctx:     ovrTestContext(kindIncome, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "income kind with Salary accepted",
			patch: cashflowOverridePatch{Category: ovrSet(testCatSalary), Kind: ovrSet(kindIncome)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{Category: testCatSalary, Kind: ovrPtr(kindIncome)},
		},
		{
			name:    "income kind with spending category rejected",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatFood), Kind: ovrSet(kindIncome)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "spending kind with cleared category falls back to spending mapping",
			patch: cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrSet(kindSpending)},
			ctx:   ovrTestContext(kindIncome, testCatFood),
			want:  cashflowOverrideFields{Kind: ovrPtr(kindSpending)},
		},
		{
			name:    "spending kind with cleared category and generic transfer mapping rejected",
			patch:   cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrSet(kindSpending)},
			ctx:     ovrTestContext(kindIncome, ""),
			wantErr: errOverrideNeedsCategory,
		},
		{
			name:    "spending kind with cleared category and income mapping rejected",
			patch:   cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrSet(kindSpending)},
			ctx:     ovrTestContext(kindIncome, testCatSalary),
			wantErr: errOverrideNeedsCategory,
		},
		{
			name:  "income kind with cleared category and income mapping accepted",
			patch: cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrSet(kindIncome)},
			ctx:   ovrTestContext(kindSpending, testCatSalary),
			want:  cashflowOverrideFields{Kind: ovrPtr(kindIncome)},
		},
		{
			name:    "income kind with cleared category and no mapping rejected",
			patch:   cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrSet(kindIncome)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideNeedsCategory,
		},
		{
			name:    "income kind over spending mapping rejected",
			patch:   cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrSet(kindIncome)},
			ctx:     ovrTestContext(kindSpending, testCatFood),
			wantErr: errOverrideNeedsCategory,
		},
		{
			name:    "clearing category under existing spending kind on unmapped row rejected",
			cur:     cashflowOverrideFields{Category: testCatFood, Kind: ovrPtr(kindSpending)},
			patch:   cashflowOverridePatch{Category: ovrNull[string]()},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideNeedsCategory,
		},
		{
			name:  "natural spending row accepts spending category",
			patch: cashflowOverridePatch{Category: ovrSet(testCatFood)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{Category: testCatFood},
		},
		{
			name:    "natural spending row rejects income category",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatSalary)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "natural spending row rejects Uncategorized",
			patch:   cashflowOverridePatch{Category: ovrSet(categoryUncategorized)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "natural income row accepts income category",
			patch: cashflowOverridePatch{Category: ovrSet(testCatSalary)},
			ctx:   ovrTestContext(kindIncome, ""),
			want:  cashflowOverrideFields{Category: testCatSalary},
		},
		{
			name:    "natural income row rejects spending category",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatFood)},
			ctx:     ovrTestContext(kindIncome, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "natural move row rejects category",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatFood)},
			ctx:     ovrTestContext(kindMove, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "natural spending row clears category without kind override",
			cur:   cashflowOverrideFields{Category: testCatFood},
			patch: cashflowOverridePatch{Category: ovrNull[string]()},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{},
		},
		{
			name:  "offset-only patch ignores stale stored category",
			cur:   cashflowOverrideFields{Category: testCatStale, Kind: ovrPtr(kindSpending)},
			patch: cashflowOverridePatch{MonthOffset: ovrSet(1)},
			ctx:   ovrTestContext(kindSpending, ""),
			want:  cashflowOverrideFields{Category: testCatStale, Kind: ovrPtr(kindSpending), MonthOffset: ovrPtr(1)},
		},
		{
			name:    "offset-only patch still rejects bad offset on stale row",
			cur:     cashflowOverrideFields{Category: testCatStale, Kind: ovrPtr(kindSpending)},
			patch:   cashflowOverridePatch{MonthOffset: ovrSet(2)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "kind set on stale row is validated",
			cur:     cashflowOverrideFields{Category: testCatStale, Kind: ovrPtr(kindSpending)},
			patch:   cashflowOverridePatch{Kind: ovrSet(kindSpending)},
			ctx:     ovrTestContext(kindSpending, ""),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:    "category set on stale row is validated",
			cur:     cashflowOverrideFields{Category: testCatStale, Kind: ovrPtr(kindSpending)},
			patch:   cashflowOverridePatch{Category: ovrSet(testCatStale)},
			ctx:     ovrTestContext(kindSpending, testCatFood),
			wantErr: errOverrideCategoryFit,
		},
		{
			name:  "stale row cleared by category and kind null with mapping accepted",
			cur:   cashflowOverrideFields{Category: testCatStale, Kind: ovrPtr(kindSpending)},
			patch: cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrSet(kindSpending)},
			ctx:   ovrTestContext(kindIncome, testCatFood),
			want:  cashflowOverrideFields{Kind: ovrPtr(kindSpending)},
		},
		{
			name:    "clearing kind on not-counted-yet row with category rejected",
			cur:     cashflowOverrideFields{Category: testCatFood},
			patch:   cashflowOverridePatch{Kind: ovrNull[string]()},
			ctx:     ovrTestContext("", ""),
			wantErr: errOverrideNeedsKind,
		},
		{
			name:  "clearing both kind and category on not-counted-yet row accepted",
			cur:   cashflowOverrideFields{Category: testCatFood, Kind: ovrPtr(kindSpending)},
			patch: cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrNull[string]()},
			ctx:   ovrTestContext("", ""),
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
	errs := []error{
		errOverrideMonthOffset,
		errOverrideKind,
		errOverrideCategoryFit,
		errOverrideNeedsKind,
		errOverrideNeedsCategory,
	}
	for _, err := range errs {
		if msg := err.Error(); msg == "" || strings.Contains(msg, testCatFake) {
			t.Fatalf("error text %q is empty or echoes input", msg)
		}
	}

	rejected := []struct {
		name  string
		cur   cashflowOverrideFields
		patch cashflowOverridePatch
		ctx   cashflowOverrideContext
	}{
		{"fake kind", cashflowOverrideFields{}, cashflowOverridePatch{Kind: ovrSet(testCatFake)}, ovrTestContext(kindSpending, "")},
		{"fake category on move", cashflowOverrideFields{}, cashflowOverridePatch{Category: ovrSet(testCatFake), Kind: ovrSet(kindMove)}, ovrTestContext(kindSpending, "")},
		{"fake category on natural spending", cashflowOverrideFields{}, cashflowOverridePatch{Category: ovrSet(testCatFake)}, ovrTestContext(kindSpending, "")},
		{"fake category without kind", cashflowOverrideFields{}, cashflowOverridePatch{Category: ovrSet(testCatFake)}, ovrTestContext("", "")},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cashflowApplyOverrideFields(tc.cur, tc.patch, tc.ctx)
			if err == nil {
				t.Fatalf("expected an error for %s", tc.name)
			}
			if strings.Contains(err.Error(), testCatFake) {
				t.Fatalf("error %q echoes the rejected value", err.Error())
			}
		})
	}
}
