package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Category names carry the FAKE prefix, so a leak is easy to spot.

const (
	cashflowCatFakeNew      = "FAKE NEW CATEGORY"
	cashflowCatFakeOwned    = "FAKE OWNED CATEGORY"
	cashflowCatFakeRule     = "r-0c0c01"
	cashflowCatFakeSkipped  = "r-0c0c02"
	cashflowCatStamp        = "2026-12-02T00:00:00Z"
	cashflowCatOwnerSQL     = `SELECT COUNT(*) FROM cashflow_owner_categories WHERE name = ?`
	cashflowCatSeedOwnSQL   = `INSERT INTO cashflow_owner_categories(name, created_at) VALUES(?, ?)`
	cashflowCatVanishSQL    = `DELETE FROM transactions WHERE id = ?`
	cashflowCatInvalidClass = "FAKE INVALID CLASS"
)

func cashflowCatOwnerCount(t *testing.T, svc *Service, name string) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), cashflowCatOwnerSQL, name).Scan(&n); err != nil {
		t.Fatalf("count owner category: %v", err)
	}
	return n
}

// cashflowCatOwned stores an owner category and returns the setup's service.
func cashflowCatOwned(t *testing.T, name string) *Service {
	t.Helper()
	svc, _ := cashflowWriteSetup(t)
	if err := db.InsertCashflowOwnerCategory(svc.DB, name, cashflowCatStamp); err != nil {
		t.Fatalf("insert owner category: %v", err)
	}
	return svc
}

func TestDeleteOwnerCategoryUnusedSucceeds(t *testing.T) {
	svc := cashflowCatOwned(t, cashflowCatFakeOwned)
	if err := svc.DeleteCashflowOwnerCategory(context.Background(), cashflowCatFakeOwned); err != nil {
		t.Fatalf("delete unused category: %v", err)
	}
	if n := cashflowCatOwnerCount(t, svc, cashflowCatFakeOwned); n != 0 {
		t.Fatalf("owner rows = %d after delete, want 0", n)
	}
}

func TestDeleteOwnerCategoryInUseIsRefused(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, svc *Service)
	}{
		{"override of an existing transaction", func(t *testing.T, svc *Service) {
			if _, err := svc.DB.ExecContext(context.Background(), cashflowReviewInsertSQL, cashflowWriteSpendID, cashflowCatFakeOwned, cashflowCatStamp, nil, nil, nil); err != nil {
				t.Fatalf("store override: %v", err)
			}
		}},
		{"stored rule", func(t *testing.T, svc *Service) {
			if _, err := svc.DB.ExecContext(context.Background(), cashflowTestStoreRuleSQL,
				cashflowCatFakeRule, 1, testfixture.Description("spend"), "BANK", "", classSpending, cashflowCatFakeOwned); err != nil {
				t.Fatalf("store rule: %v", err)
			}
		}},
		{"skipped stored rule", func(t *testing.T, svc *Service) {
			if _, err := svc.DB.ExecContext(context.Background(), cashflowTestStoreRuleSQL,
				cashflowCatFakeSkipped, 2, testfixture.Description("spend"), "BANK", "", cashflowCatInvalidClass, cashflowCatFakeOwned); err != nil {
				t.Fatalf("store skipped rule: %v", err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := cashflowCatOwned(t, cashflowCatFakeOwned)
			tc.setup(t, svc)
			before := cashflowRuleState(t, svc)
			if err := svc.DeleteCashflowOwnerCategory(context.Background(), cashflowCatFakeOwned); err != errRuleCategoryUsed {
				t.Fatalf("err = %v, want %v", err, errRuleCategoryUsed)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("db changed after a refused delete\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

func TestDeleteOwnerCategoryVanishedOverrideDoesNotBlock(t *testing.T) {
	svc := cashflowCatOwned(t, cashflowCatFakeOwned)
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, cashflowReviewInsertSQL, cashflowWriteExchange, cashflowCatFakeOwned, cashflowCatStamp, nil, nil, nil); err != nil {
		t.Fatalf("store override: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, cashflowCatVanishSQL, cashflowWriteExchange); err != nil {
		t.Fatalf("remove transaction: %v", err)
	}
	if err := svc.DeleteCashflowOwnerCategory(ctx, cashflowCatFakeOwned); err != nil {
		t.Fatalf("delete with only a vanished override: %v", err)
	}
}

func TestDeleteSeedCategoryIsNotFound(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	ctx := context.Background()
	if err := svc.DeleteCashflowOwnerCategory(ctx, spendName); !errors.Is(err, ErrCashflowCategoryNotFound) {
		t.Fatalf("seed delete: err = %v, want %v", err, ErrCashflowCategoryNotFound)
	}
	if _, err := svc.DB.ExecContext(ctx, cashflowCatSeedOwnSQL, spendName, cashflowCatStamp); err != nil {
		t.Fatalf("store owner row with a seed name: %v", err)
	}
	if err := svc.DeleteCashflowOwnerCategory(ctx, spendName); !errors.Is(err, ErrCashflowCategoryNotFound) {
		t.Fatalf("owner row with a seed name: err = %v, want %v", err, ErrCashflowCategoryNotFound)
	}
	if n := cashflowCatOwnerCount(t, svc, spendName); n != 1 {
		t.Fatalf("owner rows = %d after refused delete, want 1", n)
	}
	if err := svc.DeleteCashflowOwnerCategory(ctx, cashflowCatFakeNew); !errors.Is(err, ErrCashflowCategoryNotFound) {
		t.Fatalf("unknown name: err = %v, want %v", err, ErrCashflowCategoryNotFound)
	}
}

func TestDeleteOwnerCategoryFaultLeavesDBIdentical(t *testing.T) {
	svc := cashflowCatOwned(t, cashflowCatFakeOwned)
	before := cashflowRuleState(t, svc)
	svc.cashflowRuleFault = func(s string) error {
		if s == cashflowRuleStepCategoryDelete {
			return errRuleFaultFake
		}
		return nil
	}
	if err := svc.DeleteCashflowOwnerCategory(context.Background(), cashflowCatFakeOwned); !errors.Is(err, errRuleFaultFake) {
		t.Fatalf("err = %v, want the forced failure", err)
	}
	if after := cashflowRuleState(t, svc); after != before {
		t.Fatalf("db changed after a failed delete\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestPatchNewCategoryCreatesCategoryAndOverride(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	if _, err := svc.PatchCashflowOverride(context.Background(), cashflowWriteSpendID, cashflowWriteParse(t, `{"new_category":"`+cashflowCatFakeNew+`"}`)); err != nil {
		t.Fatalf("patch with new category: %v", err)
	}
	if n := cashflowCatOwnerCount(t, svc, cashflowCatFakeNew); n != 1 {
		t.Fatalf("owner rows = %d, want 1", n)
	}
	got, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
	if !ok || got.Category != cashflowCatFakeNew {
		t.Fatalf("override = %+v (present %v), want category %q", got, ok, cashflowCatFakeNew)
	}
}

func TestPatchNewCategoryRefusedWritesNothing(t *testing.T) {
	cases := []struct {
		name string
		body func(spend string) string
		want error
	}{
		{"taken seed name", func(spend string) string { return `{"new_category":"` + spend + `"}` }, errRuleCategoryTake},
		{"taken case variant", func(spend string) string { return `{"new_category":"` + strings.ToLower(spend) + `"}` }, errRuleCategoryTake},
		{"blank name", func(string) string { return `{"new_category":"   "}` }, errRuleCategoryName},
		{"reserved name", func(string) string { return `{"new_category":"Uncategorized"}` }, errRuleCategoryName},
		{"kind that does not fit", func(string) string {
			return `{"new_category":"` + cashflowCatFakeNew + `","kind":"income"}`
		}, errOverrideCategoryFit},
		{"category naming another name", func(string) string {
			return `{"new_category":"` + cashflowCatFakeNew + `","category":"` + cashflowCatFakeOwned + `"}`
		}, errOverrideBody},
		{"null new category", func(string) string { return `{"new_category":null}` }, errOverrideBody},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, spend := cashflowWriteSetup(t)
			before := cashflowRuleState(t, svc)
			dump := cashflowWriteDump(t, svc)
			_, err := svc.PatchCashflowOverride(context.Background(), cashflowWriteSpendID, cashflowWriteParse(t, tc.body(spend)))
			if err == nil {
				t.Fatalf("patch accepted, want a refusal")
			}
			if tc.want != nil && err != tc.want {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("db changed after a refused patch\nbefore:\n%s\nafter:\n%s", before, after)
			}
			if after := cashflowWriteDump(t, svc); after != dump {
				t.Fatalf("overrides changed after a refused patch")
			}
		})
	}
}

func TestPatchNewCategoryFaultAtEachStepLeavesDBIdentical(t *testing.T) {
	steps := []string{cashflowRuleStepCategory, cashflowRuleStepOverride}
	for _, step := range steps {
		t.Run(step, func(t *testing.T) {
			svc, _ := cashflowWriteSetup(t)
			before := cashflowRuleState(t, svc)
			svc.cashflowRuleFault = func(s string) error {
				if s == step {
					return errRuleFaultFake
				}
				return nil
			}
			_, err := svc.PatchCashflowOverride(context.Background(), cashflowWriteSpendID, cashflowWriteParse(t, `{"new_category":"`+cashflowCatFakeNew+`"}`))
			if !errors.Is(err, errRuleFaultFake) {
				t.Fatalf("err = %v, want the forced failure", err)
			}
			if n := cashflowCatOwnerCount(t, svc, cashflowCatFakeNew); n != 0 {
				t.Fatalf("owner rows = %d after a failed patch, want 0", n)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("db changed after a failed patch\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

// A category deleted after the request was read and before the lock is refused by the kinds read under the lock.
func TestPatchCategoryDeletedBeforeLockIsRefused(t *testing.T) {
	svc := cashflowCatOwned(t, cashflowCatFakeOwned)
	ctx := context.Background()
	beforeLock := func() {
		if err := svc.DeleteCashflowOwnerCategory(ctx, cashflowCatFakeOwned); err != nil {
			t.Errorf("concurrent delete: %v", err)
		}
	}
	_, err := svc.patchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"category":"`+cashflowCatFakeOwned+`","kind":"spending"}`), beforeLock)
	if err == nil {
		t.Fatalf("patch naming a deleted category accepted")
	}
	if _, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID); ok {
		t.Fatalf("override written for a deleted category")
	}
}

func TestPatchRowDeletedBeforeLockWritesNothing(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	ctx := context.Background()
	beforeLock := func() {
		if _, err := svc.DB.ExecContext(ctx, cashflowCatVanishSQL, cashflowWriteSpendID); err != nil {
			t.Errorf("concurrent delete: %v", err)
		}
	}
	_, err := svc.patchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"reviewed":true}`), beforeLock)
	if !errors.Is(err, ErrCashflowTransactionNotFound) {
		t.Fatalf("err = %v, want %v", err, ErrCashflowTransactionNotFound)
	}
	if _, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID); ok {
		t.Fatalf("override written for a deleted row")
	}
}

// A row changed before the lock is judged as stored: the move kind stays, so a spending category is refused.
func TestPatchRowChangedBeforeLockIsJudgedOnStoredState(t *testing.T) {
	svc, spend := cashflowWriteSetup(t)
	ctx := context.Background()
	beforeLock := func() {
		if _, err := svc.DB.ExecContext(ctx, cashflowReviewInsertSQL, cashflowWriteSpendID, "", cashflowCatStamp, nil, kindMove, nil); err != nil {
			t.Errorf("concurrent kind: %v", err)
		}
	}
	_, err := svc.patchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"category":"`+spend+`"}`), beforeLock)
	if err == nil {
		t.Fatalf("category accepted on a row a concurrent edit made a move")
	}
	got, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
	if !ok || got.Kind == nil || *got.Kind != kindMove || got.Category != "" {
		t.Fatalf("stored override = %+v (present %v), want the concurrent move kept", got, ok)
	}
}

func TestPatchNewCategoryDeleteInUseRoundTrip(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	ctx := context.Background()
	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"new_category":"`+cashflowCatFakeNew+`"}`)); err != nil {
		t.Fatalf("patch with new category: %v", err)
	}
	if err := svc.DeleteCashflowOwnerCategory(ctx, cashflowCatFakeNew); err != errRuleCategoryUsed {
		t.Fatalf("delete of a category an override names: err = %v, want %v", err, errRuleCategoryUsed)
	}
}

// A client that disconnects inside the locked section must not strand the write lock: the save finishes,
// and the next write from a live request goes through.
func TestPatchCancelDuringLockedSaveLeavesLockFree(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.cashflowRuleFault = func(step string) error {
		if step == cashflowRuleStepOverride {
			cancel()
		}
		return nil
	}
	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"month_offset":1}`)); err != nil {
		t.Fatalf("locked save after the request was cancelled: %v", err)
	}
	svc.cashflowRuleFault = nil
	follow, stop := context.WithTimeout(context.Background(), cashflowCatFollowTimeout)
	defer stop()
	if _, err := svc.PatchCashflowOverride(follow, cashflowWriteSpendID, cashflowWriteParse(t, `{"month_offset":-1}`)); err != nil {
		t.Fatalf("write after a cancelled save: %v", err)
	}
}

func TestDeleteCategoryCancelDuringLockedDeleteLeavesLockFree(t *testing.T) {
	svc := cashflowCatOwned(t, cashflowCatFakeOwned)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.cashflowRuleFault = func(step string) error {
		if step == cashflowRuleStepCategoryDelete {
			cancel()
		}
		return nil
	}
	if err := svc.DeleteCashflowOwnerCategory(ctx, cashflowCatFakeOwned); err != nil {
		t.Fatalf("locked delete after the request was cancelled: %v", err)
	}
	svc.cashflowRuleFault = nil
	follow, stop := context.WithTimeout(context.Background(), cashflowCatFollowTimeout)
	defer stop()
	if _, err := svc.PatchCashflowOverride(follow, cashflowWriteSpendID, cashflowWriteParse(t, `{"new_category":"`+cashflowCatFakeNew+`"}`)); err != nil {
		t.Fatalf("write after a cancelled delete: %v", err)
	}
}

const cashflowCatFollowTimeout = 5 * time.Second

// A panic inside the locked section must not leave the only pool connection in an open transaction: a
// following write has to be committed, and a fresh connection has to see it.
func TestPanicInLockedWriteRollsBackForLaterWrites(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	ctx := context.Background()
	svc.DB.SetMaxOpenConns(1)
	svc.cashflowRuleFault = func(step string) error {
		if step == cashflowRuleStepOverride {
			panic("fake panic inside the locked write")
		}
		return nil
	}
	func() {
		defer func() { _ = recover() }()
		_, _ = svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"month_offset":1}`))
	}()
	svc.cashflowRuleFault = nil
	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"month_offset":-1}`)); err != nil {
		t.Fatalf("write after a panic: %v", err)
	}
	svc.DB.SetMaxOpenConns(2)
	first, err := svc.DB.Conn(ctx)
	if err != nil {
		t.Fatalf("first connection: %v", err)
	}
	defer func() { _ = first.Close() }()
	second, err := svc.DB.Conn(ctx)
	if err != nil {
		t.Fatalf("second connection: %v", err)
	}
	defer func() { _ = second.Close() }()
	var month sql.NullInt64
	if err := second.QueryRowContext(ctx, cashflowWriteStoredSQL, cashflowWriteSpendID).Scan(new(string), &month, new(sql.NullString), new(sql.NullInt64), new(string)); err != nil {
		t.Fatalf("read from a second connection: %v", err)
	}
	if !month.Valid || month.Int64 != -1 {
		t.Fatalf("month offset from a second connection = %+v, want -1", month)
	}
}

// A seed release can add a name the owner already has. The seed provides it, so the list leaves it out.
func TestRulesListLeavesOutNamesTheSeedProvides(t *testing.T) {
	svc, spend := cashflowWriteSetup(t)
	ctx := context.Background()
	if err := db.InsertCashflowOwnerCategory(svc.DB, cashflowCatFakeOwned, cashflowCatStamp); err != nil {
		t.Fatalf("insert owner category: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, cashflowCatSeedOwnSQL, spend, cashflowCatStamp); err != nil {
		t.Fatalf("store owner row with a seed name: %v", err)
	}
	list, err := svc.CashflowRulesList(ctx)
	if err != nil {
		t.Fatalf("rules list: %v", err)
	}
	seen := map[string]bool{}
	for _, c := range list.OwnerCategories {
		seen[c.Name] = true
	}
	if seen[spend] {
		t.Fatalf("the list shows a seed name as an owner category")
	}
	if !seen[cashflowCatFakeOwned] {
		t.Fatalf("the list lost an owner category it should show")
	}
}

// A category deleted between the request and the lock is refused by a rule create, with nothing written.
func TestCreateRuleCategoryDeletedBeforeLockIsRefused(t *testing.T) {
	svc, _ := cashflowCatOwnedSetup(t)
	ctx := context.Background()
	var before string
	d, err := ParseCashflowRuleBody(cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": cashflowCatFakeOwned},
	}))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	beforeLock := func() {
		if err := svc.DeleteCashflowOwnerCategory(ctx, cashflowCatFakeOwned); err != nil {
			t.Errorf("concurrent delete: %v", err)
		}
		before = cashflowRuleState(t, svc)
	}
	if _, err := svc.createCashflowRule(ctx, d, beforeLock); err == nil {
		t.Fatalf("rule naming a deleted category accepted")
	}
	if after := cashflowRuleState(t, svc); after != before {
		t.Fatalf("db changed after a refused rule create\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// A category deleted between the request and the lock is refused by a rule edit, with nothing written.
func TestUpdateRuleCategoryDeletedBeforeLockIsRefused(t *testing.T) {
	svc, spend := cashflowCatOwnedSetup(t)
	ctx := context.Background()
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spend},
	})
	var before string
	edit := cashflowRuleEditBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": cashflowCatFakeOwned},
		"revision": 1,
	})
	beforeLock := func() {
		if err := svc.DeleteCashflowOwnerCategory(ctx, cashflowCatFakeOwned); err != nil {
			t.Errorf("concurrent delete: %v", err)
		}
		before = cashflowRuleState(t, svc)
	}
	if _, err := svc.updateCashflowRule(ctx, id, edit, beforeLock); err == nil {
		t.Fatalf("edit naming a deleted category accepted")
	}
	if after := cashflowRuleState(t, svc); after != before {
		t.Fatalf("db changed after a refused rule edit\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// cashflowCatOwnedSetup is cashflowCatOwned for a test that also needs a seed spending name.
func cashflowCatOwnedSetup(t *testing.T) (*Service, string) {
	t.Helper()
	svc := cashflowCatOwned(t, cashflowCatFakeOwned)
	return svc, cashflowWriteSpendingName(t, svc)
}
