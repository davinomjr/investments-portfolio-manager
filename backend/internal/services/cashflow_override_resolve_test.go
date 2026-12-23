package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

func ovrStateEqual(a, b cashflowOverrideState) bool {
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
	if (a.Reviewed == nil) != (b.Reviewed == nil) || (a.Reviewed != nil && *a.Reviewed != *b.Reviewed) {
		return false
	}
	return true
}

func TestCashflowResolveOverride(t *testing.T) {
	ctxSpend := ovrTestContext(kindSpending, "")
	ctxNotCounted := ovrTestContext("", "")
	ctxMove := ovrTestContext(kindSpending, "")
	ctxMove.MoveTypes = []config.RuleMoveType{config.MoveInvestment}

	tests := []struct {
		name       string
		cur        cashflowOverrideState
		patch      cashflowOverridePatch
		ctx        cashflowOverrideContext
		want       cashflowOverrideState
		wantRemove bool
		wantErr    error
	}{
		// Implicit reviewed: set by a write that sets a field.
		{
			name:  "setting category on natural spending row sets reviewed",
			patch: cashflowOverridePatch{Category: ovrSet(testCatFood)},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Category: testCatFood, Reviewed: ovrPtr(true)},
		},
		{
			name:  "setting offset +1 sets reviewed",
			patch: cashflowOverridePatch{MonthOffset: ovrSet(1)},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{MonthOffset: ovrPtr(1), Reviewed: ovrPtr(true)},
		},
		{
			name:  "setting spending kind with valid category sets reviewed",
			patch: cashflowOverridePatch{Category: ovrSet(testCatFood), Kind: ovrSet(kindSpending)},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Category: testCatFood, Kind: ovrPtr(kindSpending), Reviewed: ovrPtr(true)},
		},

		// Clearing does not set reviewed.
		{
			name:       "clearing category alone leaves nothing to store",
			cur:        cashflowOverrideState{Category: testCatFood},
			patch:      cashflowOverridePatch{Category: ovrNull[string]()},
			ctx:        ctxSpend,
			want:       cashflowOverrideState{},
			wantRemove: true,
		},
		{
			name:  "clearing offset does not set reviewed",
			cur:   cashflowOverrideState{Category: testCatFood},
			patch: cashflowOverridePatch{MonthOffset: ovrNull[int]()},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Category: testCatFood},
		},
		{
			name:  "offset 0 does not set reviewed",
			cur:   cashflowOverrideState{Category: testCatFood, MonthOffset: ovrPtr(-1)},
			patch: cashflowOverridePatch{MonthOffset: ovrSet(0)},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Category: testCatFood},
		},
		{
			name:  "clearing kind does not set reviewed",
			cur:   cashflowOverrideState{Category: testCatFood, Kind: ovrPtr(kindSpending)},
			patch: cashflowOverridePatch{Kind: ovrNull[string]()},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Category: testCatFood},
		},
		{
			name:       "clearing only offset on row with nothing else removes it",
			cur:        cashflowOverrideState{MonthOffset: ovrPtr(1)},
			patch:      cashflowOverridePatch{MonthOffset: ovrNull[int]()},
			ctx:        ctxSpend,
			want:       cashflowOverrideState{},
			wantRemove: true,
		},
		{
			name:       "offset 0 on row with only offset removes it",
			cur:        cashflowOverrideState{MonthOffset: ovrPtr(-1)},
			patch:      cashflowOverridePatch{MonthOffset: ovrSet(0)},
			ctx:        ctxSpend,
			want:       cashflowOverrideState{},
			wantRemove: true,
		},

		// Explicit reviewed.
		{
			name:  "explicit true on normal row sets reviewed",
			cur:   cashflowOverrideState{Category: testCatFood},
			patch: cashflowOverridePatch{Reviewed: ovrSet(true)},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Category: testCatFood, Reviewed: ovrPtr(true)},
		},
		{
			name:  "reviewed-only true on normal row creates reviewed state",
			patch: cashflowOverridePatch{Reviewed: ovrSet(true)},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Reviewed: ovrPtr(true)},
		},
		{
			name:  "explicit false on reviewed row un-reviews",
			cur:   cashflowOverrideState{Category: testCatFood, Reviewed: ovrPtr(true)},
			patch: cashflowOverridePatch{Reviewed: ovrSet(false)},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Category: testCatFood},
		},
		{
			name:  "explicit null on reviewed row un-reviews",
			cur:   cashflowOverrideState{Category: testCatFood, Reviewed: ovrPtr(true)},
			patch: cashflowOverridePatch{Reviewed: ovrNull[bool]()},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Category: testCatFood},
		},
		{
			name:       "un-review of row with only reviewed removes it",
			cur:        cashflowOverrideState{Reviewed: ovrPtr(true)},
			patch:      cashflowOverridePatch{Reviewed: ovrSet(false)},
			ctx:        ctxSpend,
			want:       cashflowOverrideState{},
			wantRemove: true,
		},
		{
			name:       "explicit false on empty row never stores false",
			patch:      cashflowOverridePatch{Reviewed: ovrSet(false)},
			ctx:        ctxSpend,
			want:       cashflowOverrideState{},
			wantRemove: true,
		},

		// Not-counted-yet rows (NaturalKind "").
		{
			name:    "explicit reviewed true without kind rejected",
			patch:   cashflowOverridePatch{Reviewed: ovrSet(true)},
			ctx:     ctxNotCounted,
			wantErr: errOverrideReviewedNeedsKind,
		},
		{
			name:    "category without kind on not-counted-yet row rejected",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatFood)},
			ctx:     ctxNotCounted,
			wantErr: errOverrideNeedsKind,
		},
		{
			name:  "offset-only write on not-counted-yet row does not set reviewed",
			patch: cashflowOverridePatch{MonthOffset: ovrSet(1)},
			ctx:   ctxNotCounted,
			want:  cashflowOverrideState{MonthOffset: ovrPtr(1)},
		},
		{
			name:  "offset-only write clears stale reviewed on not-counted-yet row",
			cur:   cashflowOverrideState{Reviewed: ovrPtr(true)},
			patch: cashflowOverridePatch{MonthOffset: ovrSet(1)},
			ctx:   ctxNotCounted,
			want:  cashflowOverrideState{MonthOffset: ovrPtr(1)},
		},
		{
			name:  "category with kind in effect from current row sets reviewed",
			cur:   cashflowOverrideState{Kind: ovrPtr(kindSpending)},
			patch: cashflowOverridePatch{Category: ovrSet(testCatFood)},
			ctx:   ctxNotCounted,
			want:  cashflowOverrideState{Category: testCatFood, Kind: ovrPtr(kindSpending), Reviewed: ovrPtr(true)},
		},
		{
			name:  "kind and category in same patch set reviewed",
			patch: cashflowOverridePatch{Category: ovrSet(testCatFood), Kind: ovrSet(kindSpending)},
			ctx:   ctxNotCounted,
			want:  cashflowOverrideState{Category: testCatFood, Kind: ovrPtr(kindSpending), Reviewed: ovrPtr(true)},
		},
		{
			name:  "explicit true succeeds when same patch sets kind",
			patch: cashflowOverridePatch{Category: ovrSet(testCatFood), Kind: ovrSet(kindSpending), Reviewed: ovrSet(true)},
			ctx:   ctxNotCounted,
			want:  cashflowOverrideState{Category: testCatFood, Kind: ovrPtr(kindSpending), Reviewed: ovrPtr(true)},
		},
		{
			name:       "clearing kind and category on not-counted-yet row clears reviewed and removes",
			cur:        cashflowOverrideState{Category: testCatFood, Kind: ovrPtr(kindSpending), Reviewed: ovrPtr(true)},
			patch:      cashflowOverridePatch{Category: ovrNull[string](), Kind: ovrNull[string]()},
			ctx:        ctxNotCounted,
			want:       cashflowOverrideState{},
			wantRemove: true,
		},
		{
			name:    "explicit true with offset-only patch on not-counted-yet row rejected",
			patch:   cashflowOverridePatch{MonthOffset: ovrSet(1), Reviewed: ovrSet(true)},
			ctx:     ctxNotCounted,
			wantErr: errOverrideReviewedNeedsKind,
		},
		{
			name:       "explicit false on not-counted-yet row clears without error",
			cur:        cashflowOverrideState{Reviewed: ovrPtr(true)},
			patch:      cashflowOverridePatch{Reviewed: ovrSet(false)},
			ctx:        ctxNotCounted,
			want:       cashflowOverrideState{},
			wantRemove: true,
		},
		{
			name:  "explicit false wins over a set field in the same patch",
			cur:   cashflowOverrideState{Reviewed: ovrPtr(true)},
			patch: cashflowOverridePatch{Category: ovrSet(testCatFood), Reviewed: ovrSet(false)},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Category: testCatFood},
		},
		{
			name:  "clearing category on reviewed row keeps reviewed",
			cur:   cashflowOverrideState{Category: testCatFood, Reviewed: ovrPtr(true)},
			patch: cashflowOverridePatch{Category: ovrNull[string]()},
			ctx:   ctxSpend,
			want:  cashflowOverrideState{Reviewed: ovrPtr(true)},
		},
		{
			name:    "empty kind value rejected before reviewed logic",
			patch:   cashflowOverridePatch{Kind: ovrSet("")},
			ctx:     ctxSpend,
			wantErr: errOverrideKind,
		},
		{
			name:    "clearing kind alone while category remains rejected",
			cur:     cashflowOverrideState{Category: testCatFood, Kind: ovrPtr(kindSpending), Reviewed: ovrPtr(true)},
			patch:   cashflowOverridePatch{Kind: ovrNull[string]()},
			ctx:     ctxNotCounted,
			wantErr: errOverrideNeedsKind,
		},

		// Fit errors propagate and nothing is written.
		{
			name:    "offset out of range propagates",
			cur:     cashflowOverrideState{Category: testCatFood},
			patch:   cashflowOverridePatch{MonthOffset: ovrSet(2)},
			ctx:     ctxSpend,
			wantErr: errOverrideMonthOffset,
		},
		{
			name:    "move with category propagates fit error",
			patch:   cashflowOverridePatch{Category: ovrSet(testCatFood), Kind: ovrSet(kindMove), MoveType: ovrSet(config.MoveInvestment)},
			ctx:     ctxMove,
			wantErr: errOverrideCategoryFit,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, remove, err := cashflowResolveOverride(tc.cur, tc.patch, tc.ctx)
			if err != tc.wantErr {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if !ovrStateEqual(got, cashflowOverrideState{}) || remove {
					t.Fatalf("on error got %+v remove=%v, want zero result and remove=false", got, remove)
				}
				return
			}
			if remove != tc.wantRemove {
				t.Fatalf("remove = %v, want %v", remove, tc.wantRemove)
			}
			if !ovrStateEqual(got, tc.want) {
				t.Fatalf("state = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCashflowResolveOverrideDoesNotAliasInputs(t *testing.T) {
	cur := cashflowOverrideState{
		Category:    testCatFood,
		MonthOffset: ovrPtr(-1),
		Kind:        ovrPtr(kindSpending),
		Reviewed:    ovrPtr(true),
	}
	ctx := ovrTestContext(kindSpending, testCatFood)
	spendingBefore := len(ctx.SpendingCategories)

	// Touches only the category, so every pointer in the result comes from a copy.
	patch := cashflowOverridePatch{Category: ovrSet(testCatFood)}
	res, _, err := cashflowResolveOverride(cur, patch, ctx)
	if err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	if res.MonthOffset == cur.MonthOffset || res.Kind == cur.Kind || res.Reviewed == cur.Reviewed {
		t.Fatalf("result shares a pointer with cur")
	}

	*res.MonthOffset = 99
	*res.Kind = testKindTransfer
	*res.Reviewed = false

	if *cur.MonthOffset != -1 || *cur.Kind != kindSpending || !*cur.Reviewed {
		t.Fatalf("cur was mutated through the result: %+v", cur)
	}
	if len(ctx.SpendingCategories) != spendingBefore {
		t.Fatalf("ctx was mutated")
	}
}
