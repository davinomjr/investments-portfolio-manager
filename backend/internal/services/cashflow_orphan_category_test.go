package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowOrphanCategoryID = "orphan-cat-id"
	cashflowOrphanMapped     = "Groceries"
	cashflowOrphanStale      = "Shopping"
	cashflowOrphanAmount     = -40.0
	cashflowOrphanDate       = "2026-05-10"
	cashflowOrphanToday      = "2026-05-15"
)

func cashflowOrphanSeed(names ...string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}

// cashflowOrphanInput is a bank row mapped to class and category, with an optional override.
func cashflowOrphanInput(class, category string, override *cashflowOverride) cashflowInput {
	return cashflowInput{
		Row: cashflowRow{
			ID:               "orphan-row",
			AccountID:        "orphan-account",
			Date:             cashflowOrphanDate,
			Description:      testfixture.Description("orphan category row"),
			Type:             txTypeDebit,
			Status:           txStatusPosted,
			PluggyCategoryID: cashflowOrphanCategoryID,
			SourceClass:      "",
			Amount:           cashflowOrphanAmount,
		},
		AccountType: accountTypeBank,
		Override:    override,
		Classes:     map[string]cashflowClassEntry{cashflowOrphanCategoryID: {Class: class, Category: category}},
		Today:       cashflowOrphanToday,
	}
}

func cashflowOrphanData(seed map[string]bool, in ...cashflowInput) cashflowData {
	return cashflowData{Today: cashflowOrphanToday, Inputs: in, SeedCategories: seed}
}

func cashflowOrphanKind(k string) *string { return &k }

func TestCashflowOrphanOverrideFallsBackToMappedCategory(t *testing.T) {
	seedWithoutStale := cashflowOrphanSeed(cashflowOrphanMapped, categoryUncategorized)
	seedWithStale := cashflowOrphanSeed(cashflowOrphanMapped, cashflowOrphanStale, categoryUncategorized)

	tests := []struct {
		name    string
		seed    map[string]bool
		input   cashflowInput
		wantCat string
	}{
		{
			name:    "seed still has the override: override wins",
			seed:    seedWithStale,
			input:   cashflowOrphanInput(classSpending, cashflowOrphanMapped, &cashflowOverride{Category: cashflowOrphanStale}),
			wantCat: cashflowOrphanStale,
		},
		{
			name:    "orphan override on a spending row reads the mapped category",
			seed:    seedWithoutStale,
			input:   cashflowOrphanInput(classSpending, cashflowOrphanMapped, &cashflowOverride{Category: cashflowOrphanStale, Kind: cashflowOrphanKind(kindSpending)}),
			wantCat: cashflowOrphanMapped,
		},
		{
			name:    "orphan override with no owner category on the mapping reads Uncategorized",
			seed:    seedWithoutStale,
			input:   cashflowOrphanInput(classGenericTransfer, "", &cashflowOverride{Category: cashflowOrphanStale}),
			wantCat: categoryUncategorized,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowOrphanData(tt.seed, tt.input).classifyAll()
			if len(got) != 1 {
				t.Fatalf("classified %d rows, want 1", len(got))
			}
			if got[0].Result.Category != tt.wantCat {
				t.Errorf("Result.Category = %q, want %q", got[0].Result.Category, tt.wantCat)
			}
		})
	}
}

func TestCashflowOrphanOverrideKeepsStoredInput(t *testing.T) {
	seed := cashflowOrphanSeed(cashflowOrphanMapped, categoryUncategorized)
	in := cashflowOrphanInput(classSpending, cashflowOrphanMapped, &cashflowOverride{Category: cashflowOrphanStale})
	data := cashflowOrphanData(seed, in)

	got := data.classifyAll()
	if got[0].Input.Override == nil || got[0].Input.Override.Category != cashflowOrphanStale {
		t.Errorf("classified Input.Override = %+v, want stored category %q", got[0].Input.Override, cashflowOrphanStale)
	}
	if data.Inputs[0].Override == nil || data.Inputs[0].Override.Category != cashflowOrphanStale {
		t.Errorf("loaded Override.Category mutated to %+v", data.Inputs[0].Override)
	}
}

func TestCashflowOrphanOverrideQueueMembership(t *testing.T) {
	seed := cashflowOrphanSeed(cashflowOrphanMapped, categoryUncategorized)
	reviewed := true

	flagged := cashflowOrphanInput("", "", &cashflowOverride{Category: cashflowOrphanStale, Reviewed: &reviewed})
	plain := cashflowOrphanInput(classSpending, cashflowOrphanMapped, &cashflowOverride{Category: cashflowOrphanStale})

	rows := cashflowOrphanData(seed, flagged, plain).classifyAll()
	if !cashflowInReview(rows[0], seed) {
		t.Errorf("flagged reviewed row with orphan category left the queue")
	}
	if cashflowInReview(rows[1], seed) {
		t.Errorf("mapped spending row with orphan category was queued")
	}
}

func TestCashflowOrphanOverrideEmptySeedChangesNothing(t *testing.T) {
	in := cashflowOrphanInput(classSpending, cashflowOrphanMapped, &cashflowOverride{Category: cashflowOrphanStale})
	got := cashflowOrphanData(map[string]bool{}, in).classifyAll()
	if got[0].Result.Category != cashflowOrphanStale {
		t.Errorf("with empty seed Result.Category = %q, want stored %q", got[0].Result.Category, cashflowOrphanStale)
	}
}

// Every read path must agree with the list: the PATCH response, an empty PATCH and the
// single-row read all show the effective category, while the stored override stays visible.
func TestCashflowOrphanOverrideReadPathsAgreeWithList(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	ctx := context.Background()
	const stale = "fake-orphan-stale-category"
	if _, err := svc.DB.ExecContext(ctx, cashflowReviewInsertSQL, cashflowWriteSpendID, stale, cashflowWriteStamp, nil, nil, nil); err != nil {
		t.Fatalf("insert orphan override: %v", err)
	}

	page, err := svc.CashflowTransactions(ctx, CashflowTransactionFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var want string
	for _, it := range page.Items {
		if it.ID == cashflowWriteSpendID {
			want = it.Category
		}
	}
	if want == "" || want == stale {
		t.Fatalf("list category for the row = %q, want the effective category (not %q)", want, stale)
	}

	patched, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{}`))
	if err != nil {
		t.Fatalf("empty patch: %v", err)
	}
	if patched.Category != want {
		t.Errorf("empty PATCH Category = %q, want effective %q", patched.Category, want)
	}
	if patched.Override == nil || patched.Override.Category != stale {
		t.Errorf("empty PATCH Override = %+v, want stored category %q", patched.Override, stale)
	}

	read, err := svc.cashflowTransactionByID(ctx, cashflowWriteSpendID)
	if err != nil {
		t.Fatalf("read by id: %v", err)
	}
	if read.Category != want {
		t.Errorf("read by id Category = %q, want effective %q", read.Category, want)
	}
	if read.Override == nil || read.Override.Category != stale {
		t.Errorf("read by id Override = %+v, want stored category %q", read.Override, stale)
	}
}

func TestCashflowOrphanOverrideNilSeedChangesNothing(t *testing.T) {
	in := cashflowOrphanInput(classSpending, cashflowOrphanMapped, &cashflowOverride{Category: cashflowOrphanStale})
	got := cashflowOrphanData(nil, in).classifyAll()
	if got[0].Result.Category != cashflowOrphanStale {
		t.Errorf("with nil seed Result.Category = %q, want stored %q", got[0].Result.Category, cashflowOrphanStale)
	}
}
