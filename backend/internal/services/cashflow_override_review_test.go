package services

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	cashflowReviewCardID         = "tx-review-card"
	cashflowReviewCardAcc        = "write-card"
	cashflowReviewInsertSQL      = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed) VALUES(?, ?, ?, ?, ?, ?)`
	cashflowReviewRacePasses     = 10
	cashflowReviewDeleteSQL      = `DELETE FROM transaction_overrides`
	cashflowReviewReviewedStored = 1
)

// A concurrent writer that lands after the load and before the transaction must be seen:
// the patch starts from the stored row, so it keeps the category the other writer set.
func TestPatchCashflowOverrideRereadsStoredStateInsideTransaction(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()

	concurrent := func() {
		if _, err := svc.DB.ExecContext(ctx, cashflowReviewInsertSQL, cashflowWriteSpendID, cat, cashflowWriteStamp, nil, nil, cashflowReviewReviewedStored); err != nil {
			t.Errorf("concurrent write: %v", err)
		}
	}
	if _, err := svc.patchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"month_offset":1}`), concurrent); err != nil {
		t.Fatalf("patch: %v", err)
	}
	got, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
	if !ok || got.Category != cat || !intPtrEqual(got.MonthOffset, ptrInt(1)) || !intPtrEqual(got.Reviewed, ptrInt(1)) {
		t.Fatalf("stored %+v ok=%v, want category %q, offset 1 and reviewed 1", got, ok, cat)
	}
}

// Two writers on different fields of one row must both survive. The pool holds one
// connection, so the transactions run one after the other; the assertion is the final row.
func TestPatchCashflowOverrideConcurrentFieldsKeepBoth(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()
	bodies := []string{fmt.Sprintf(`{"category":%q}`, cat), `{"month_offset":1}`}

	for pass := 0; pass < cashflowReviewRacePasses; pass++ {
		if _, err := svc.DB.ExecContext(ctx, cashflowReviewDeleteSQL); err != nil {
			t.Fatalf("reset overrides: %v", err)
		}
		var wg sync.WaitGroup
		errs := make(chan error, len(bodies))
		for _, body := range bodies {
			p, err := ParseCashflowOverridePatch([]byte(body))
			if err != nil {
				t.Fatalf("parse %s: %v", body, err)
			}
			wg.Add(1)
			go func(p CashflowOverridePatch) {
				defer wg.Done()
				_, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, p)
				errs <- err
			}(p)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("pass %d: concurrent patch: %v", pass, err)
			}
		}
		got, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
		if !ok || got.Category != cat || !intPtrEqual(got.MonthOffset, ptrInt(1)) {
			t.Fatalf("pass %d: stored %+v ok=%v, want category %q and offset 1", pass, got, ok, cat)
		}
	}
}

// A rejected patch inside the transaction must leave the row as it was, updated_at included.
func TestPatchCashflowOverrideRejectedInsideTransactionLeavesRowUntouched(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()
	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, fmt.Sprintf(`{"category":%q}`, cat))); err != nil {
		t.Fatalf("seed override: %v", err)
	}
	before := cashflowWriteDump(t, svc)

	_, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"category":"FAKECATVALUE"}`))
	if err == nil {
		t.Fatalf("patch with an unknown category succeeded")
	}
	if after := cashflowWriteDump(t, svc); after != before {
		t.Fatalf("rejected patch changed the row:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// An empty patch is a read: no DELETE, no updated_at bump, with or without a stored override.
func TestPatchCashflowOverrideEmptyPatchWritesNothing(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()

	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, fmt.Sprintf(`{"category":%q}`, cat))); err != nil {
		t.Fatalf("seed override: %v", err)
	}
	before := cashflowWriteDump(t, svc)
	item, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{}`))
	if err != nil {
		t.Fatalf("empty patch on overridden row: %v", err)
	}
	if after := cashflowWriteDump(t, svc); after != before {
		t.Fatalf("empty patch changed an overridden row:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if item.Override == nil || item.Override.Category != cat {
		t.Fatalf("item override = %+v, want the stored category", item.Override)
	}

	before = cashflowWriteDump(t, svc)
	item, err = svc.PatchCashflowOverride(ctx, cashflowWritePending, cashflowWriteParse(t, `{}`))
	if err != nil {
		t.Fatalf("empty patch on row without override: %v", err)
	}
	if after := cashflowWriteDump(t, svc); after != before {
		t.Fatalf("empty patch created or changed a row:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if item.Override != nil {
		t.Fatalf("item override = %+v, want nil", item.Override)
	}
}

// A card purchase is spending whatever the class, so a spending category is accepted on it.
func TestPatchCashflowOverrideCardRowAcceptsSpendingCategory(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	cashflowLoadAccount(t, svc, cashflowReviewCardAcc, cashflowWriteItem, accountTypeCredit, "CREDIT_CARD", nil, nil)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: cashflowReviewCardID, AccountID: cashflowReviewCardAcc, Date: "2026-12-10",
		Description: testfixture.Description("card"), Amount: 60, Type: txTypeDebit, Status: txStatusPosted,
		PluggyCategoryID: cashflowWriteClassID(t, svc, classSpending),
	}, "")

	item, err := svc.PatchCashflowOverride(context.Background(), cashflowReviewCardID, cashflowWriteParse(t, fmt.Sprintf(`{"category":%q}`, cat)))
	if err != nil {
		t.Fatalf("category on card row: %v", err)
	}
	if item.Bucket != string(bucketSpending) || item.Category != cat {
		t.Fatalf("item bucket/category = %q/%q, want spending/%q", item.Bucket, item.Category, cat)
	}
}

func TestParseCashflowOverridePatchRejectsDuplicateKeys(t *testing.T) {
	tests := []struct {
		name, body string
	}{
		{"same key twice", `{"category":"FAKEA","category":"FAKEB"}`},
		{"same key twice, null then value", `{"month_offset":null,"month_offset":1}`},
		{"escaped duplicate", `{"kind":"move","kind":"spending"}`},
		{"duplicate after a valid field", `{"reviewed":true,"month_offset":0,"reviewed":false}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCashflowOverridePatch([]byte(tc.body))
			if err == nil {
				t.Fatalf("duplicate key accepted")
			}
			if err.Error() != "invalid override" {
				t.Fatalf("err = %q, want the fixed text", err.Error())
			}
		})
	}
}
