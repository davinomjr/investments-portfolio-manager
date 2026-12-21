package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowWriteItem      = "write-item"
	cashflowWriteOtherItem = "write-other-item"
	cashflowWriteMarker    = "writemarker"
	cashflowWriteBankID    = "write-bank"
	cashflowWriteOtherAcc  = "write-other-bank"
	cashflowWriteSpendID   = "tx-write-spend"
	cashflowWriteExchange  = "tx-write-exchange"
	cashflowWritePending   = "tx-write-pending"
	cashflowWriteOutScope  = "tx-write-out-of-scope"
	cashflowWriteStamp     = "2026-12-15T15:00:00Z"

	cashflowWriteOverridesSQL = `SELECT transaction_id, category, updated_at, COALESCE(month_offset, ''), COALESCE(kind, ''), COALESCE(reviewed, '')
		FROM transaction_overrides ORDER BY transaction_id`
	cashflowWriteStoredSQL = `SELECT category, month_offset, kind, reviewed, updated_at FROM transaction_overrides WHERE transaction_id = ?`
	cashflowWriteCountSQL  = `SELECT COUNT(*) FROM transaction_overrides`
	cashflowWriteNameSQL   = `SELECT name FROM cashflow_categories WHERE kind = ? ORDER BY name LIMIT 1`
	cashflowWriteClassSQL  = `SELECT pluggy_category_id FROM cashflow_category_map WHERE class = ? ORDER BY pluggy_category_id LIMIT 1`
)

var cashflowWriteToday = time.Date(2026, time.December, 15, 12, 0, 0, 0, snapshotLocation)

type cashflowWriteStored struct {
	Category, UpdatedAt string
	MonthOffset         *int
	Kind                *string
	Reviewed            *int
}

// cashflowWriteSetup seeds one in-scope bank account with a posted spending row,
// an exchange row (not counted yet), a future pending row and a row in another item.
func cashflowWriteSetup(t *testing.T) (*Service, string) {
	t.Helper()
	svc := cashflowLoadService(t, []string{cashflowWriteItem}, []string{cashflowWriteMarker})
	svc.now = func() time.Time { return cashflowWriteToday }
	cashflowLoadAccount(t, svc, cashflowWriteBankID, cashflowWriteItem, accountTypeBank, "", nil, nil)
	cashflowLoadAccount(t, svc, cashflowWriteOtherAcc, cashflowWriteOtherItem, accountTypeBank, "", nil, nil)

	spendCat := cashflowWriteClassID(t, svc, classSpending)
	exchangeCat := cashflowWriteClassID(t, svc, classExchange)
	rows := []struct {
		row    testfixture.Row
		source string
	}{
		{testfixture.Row{ID: cashflowWriteSpendID, AccountID: cashflowWriteBankID, Date: "2026-12-10", Description: testfixture.Description("spend"), Amount: -50, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: spendCat}, ""},
		{testfixture.Row{ID: cashflowWriteExchange, AccountID: cashflowWriteBankID, Date: "2026-12-11", Description: testfixture.Description("exchange"), Amount: -20, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: exchangeCat}, ""},
		{testfixture.Row{ID: cashflowWritePending, AccountID: cashflowWriteBankID, Date: "2026-12-30", Description: testfixture.Description("pending"), Amount: -30, Type: txTypeDebit, Status: txStatusPending, PluggyCategoryID: spendCat}, ""},
		{testfixture.Row{ID: cashflowWriteOutScope, AccountID: cashflowWriteOtherAcc, Date: "2026-12-10", Description: testfixture.Description("outside"), Amount: -10, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: spendCat}, ""},
	}
	for _, r := range rows {
		cashflowLoadTx(t, svc, r.row, r.source)
	}
	return svc, cashflowWriteSpendingName(t, svc)
}

func cashflowWriteClassID(t *testing.T, svc *Service, class string) string {
	t.Helper()
	var id string
	if err := svc.DB.QueryRowContext(context.Background(), cashflowWriteClassSQL, class).Scan(&id); err != nil {
		t.Fatalf("seed category id for class %s: %v", class, err)
	}
	return id
}

func cashflowWriteSpendingName(t *testing.T, svc *Service) string {
	t.Helper()
	var name string
	if err := svc.DB.QueryRowContext(context.Background(), cashflowWriteNameSQL, kindSpending).Scan(&name); err != nil {
		t.Fatalf("seed spending category name: %v", err)
	}
	return name
}

func cashflowWriteParse(t *testing.T, body string) CashflowOverridePatch {
	t.Helper()
	p, err := ParseCashflowOverridePatch([]byte(body))
	if err != nil {
		t.Fatalf("parse %s: %v", body, err)
	}
	return p
}

func cashflowWriteDump(t *testing.T, svc *Service) string {
	t.Helper()
	rows, err := svc.DB.QueryContext(context.Background(), cashflowWriteOverridesSQL)
	if err != nil {
		t.Fatalf("query overrides: %v", err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var id, cat, stamp, month, kind, reviewed string
		if err := rows.Scan(&id, &cat, &stamp, &month, &kind, &reviewed); err != nil {
			t.Fatalf("scan override: %v", err)
		}
		fmt.Fprintf(&b, "%s|%s|%s|%s|%s|%s\n", id, cat, stamp, month, kind, reviewed)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate overrides: %v", err)
	}
	return b.String()
}

func cashflowWriteRead(t *testing.T, svc *Service, id string) (cashflowWriteStored, bool) {
	t.Helper()
	var (
		out      cashflowWriteStored
		month    sql.NullInt64
		kind     sql.NullString
		reviewed sql.NullInt64
	)
	err := svc.DB.QueryRowContext(context.Background(), cashflowWriteStoredSQL, id).
		Scan(&out.Category, &month, &kind, &reviewed, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return cashflowWriteStored{}, false
	}
	if err != nil {
		t.Fatalf("read override %s: %v", id, err)
	}
	if month.Valid {
		v := int(month.Int64)
		out.MonthOffset = &v
	}
	if kind.Valid {
		k := kind.String
		out.Kind = &k
	}
	if reviewed.Valid {
		v := int(reviewed.Int64)
		out.Reviewed = &v
	}
	return out, true
}

func cashflowWriteCount(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), cashflowWriteCountSQL).Scan(&n); err != nil {
		t.Fatalf("count overrides: %v", err)
	}
	return n
}

func TestPatchCashflowOverrideWritesColumns(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()

	tests := []struct {
		name string
		body string
		want cashflowWriteStored
	}{
		{
			name: "category on natural spending row stores it and implies reviewed",
			body: fmt.Sprintf(`{"category":%q}`, cat),
			want: cashflowWriteStored{Category: cat, UpdatedAt: cashflowWriteStamp, Reviewed: ptrInt(1)},
		},
		{
			name: "offset only leaves category empty and still marks reviewed",
			body: `{"month_offset":1}`,
			want: cashflowWriteStored{UpdatedAt: cashflowWriteStamp, MonthOffset: ptrInt(1), Reviewed: ptrInt(1)},
		},
		{
			name: "explicit reviewed false stores NULL",
			body: fmt.Sprintf(`{"category":%q,"reviewed":false}`, cat),
			want: cashflowWriteStored{Category: cat, UpdatedAt: cashflowWriteStamp},
		},
		{
			name: "explicit reviewed null stores NULL",
			body: `{"month_offset":-1,"reviewed":null}`,
			want: cashflowWriteStored{UpdatedAt: cashflowWriteStamp, MonthOffset: ptrInt(-1)},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.DB.ExecContext(ctx, `DELETE FROM transaction_overrides`); err != nil {
				t.Fatalf("reset overrides: %v", err)
			}
			if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, tc.body)); err != nil {
				t.Fatalf("patch: %v", err)
			}
			got, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
			if !ok {
				t.Fatalf("override row missing after write")
			}
			if got.Category != tc.want.Category || got.UpdatedAt != tc.want.UpdatedAt ||
				!intPtrEqual(got.MonthOffset, tc.want.MonthOffset) ||
				!strPtrEqual(got.Kind, tc.want.Kind) || !intPtrEqual(got.Reviewed, tc.want.Reviewed) {
				t.Fatalf("stored %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPatchCashflowOverrideEachFieldKeepsOthers(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()

	steps := []struct {
		name    string
		body    string
		want    cashflowWriteStored
		removed bool
	}{
		{
			name: "full override",
			body: fmt.Sprintf(`{"category":%q,"month_offset":1,"kind":"spending","reviewed":true}`, cat),
			want: cashflowWriteStored{Category: cat, MonthOffset: ptrInt(1), Kind: ptrStr(kindSpending), Reviewed: ptrInt(1)},
		},
		{
			name: "offset change keeps category, kind and reviewed",
			body: `{"month_offset":-1}`,
			want: cashflowWriteStored{Category: cat, MonthOffset: ptrInt(-1), Kind: ptrStr(kindSpending), Reviewed: ptrInt(1)},
		},
		{
			name: "reviewed null keeps the rest",
			body: `{"reviewed":null}`,
			want: cashflowWriteStored{Category: cat, MonthOffset: ptrInt(-1), Kind: ptrStr(kindSpending)},
		},
		{
			name:    "clearing every field deletes the row",
			body:    `{"category":null,"month_offset":null,"kind":null}`,
			removed: true,
		},
	}
	for _, st := range steps {
		t.Run(st.name, func(t *testing.T) {
			if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, st.body)); err != nil {
				t.Fatalf("patch: %v", err)
			}
			got, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
			if st.removed {
				if ok {
					t.Fatalf("row kept after clearing every field: %+v", got)
				}
				if n := cashflowWriteCount(t, svc); n != 0 {
					t.Fatalf("override rows = %d, want 0", n)
				}
				return
			}
			got.UpdatedAt = ""
			want := st.want
			want.UpdatedAt = ""
			if got.Category != want.Category || !intPtrEqual(got.MonthOffset, want.MonthOffset) ||
				!strPtrEqual(got.Kind, want.Kind) || !intPtrEqual(got.Reviewed, want.Reviewed) {
				t.Fatalf("stored %+v, want %+v", got, want)
			}
		})
	}
}

func TestPatchCashflowOverrideRejectedWritesNothing(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()
	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, fmt.Sprintf(`{"category":%q,"month_offset":1}`, cat))); err != nil {
		t.Fatalf("seed override: %v", err)
	}
	before := cashflowWriteDump(t, svc)

	tests := []struct {
		name    string
		id      string
		body    string
		wantErr error
	}{
		{"category not fitting the kind", cashflowWriteSpendID, `{"category":"no-such-category"}`, errOverrideCategoryFit},
		{"uncategorized is not a choice", cashflowWriteSpendID, fmt.Sprintf(`{"category":%q}`, categoryUncategorized), errOverrideCategoryFit},
		{"offset two", cashflowWriteSpendID, `{"month_offset":2}`, errOverrideMonthOffset},
		{"spending kind without a usable category", cashflowWriteExchange, `{"kind":"spending"}`, errOverrideNeedsCategory},
		{"category on not counted row without kind", cashflowWriteExchange, fmt.Sprintf(`{"category":%q}`, cat), errOverrideNeedsKind},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.PatchCashflowOverride(ctx, tc.id, cashflowWriteParse(t, tc.body))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if after := cashflowWriteDump(t, svc); after != before {
				t.Fatalf("override table changed:\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

func TestPatchCashflowOverrideNotCountedRow(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()

	item, err := svc.PatchCashflowOverride(ctx, cashflowWriteExchange, cashflowWriteParse(t, `{"month_offset":1}`))
	if err != nil {
		t.Fatalf("offset only on not counted row: %v", err)
	}
	if item.Bucket != string(bucketNotCounted) {
		t.Fatalf("bucket = %q, want %q", item.Bucket, bucketNotCounted)
	}
	got, _ := cashflowWriteRead(t, svc, cashflowWriteExchange)
	if got.Reviewed != nil || got.Category != "" || !intPtrEqual(got.MonthOffset, ptrInt(1)) {
		t.Fatalf("stored %+v, want offset 1 with no reviewed and no category", got)
	}

	item, err = svc.PatchCashflowOverride(ctx, cashflowWriteExchange, cashflowWriteParse(t, fmt.Sprintf(`{"kind":"spending","category":%q}`, cat)))
	if err != nil {
		t.Fatalf("kind spending with category: %v", err)
	}
	if item.Bucket != string(bucketSpending) || item.Category != cat {
		t.Fatalf("item bucket/category = %q/%q, want %q/%q", item.Bucket, item.Category, bucketSpending, cat)
	}
	got, _ = cashflowWriteRead(t, svc, cashflowWriteExchange)
	if !intPtrEqual(got.Reviewed, ptrInt(1)) || got.Category != cat || !strPtrEqual(got.Kind, ptrStr(kindSpending)) {
		t.Fatalf("stored %+v, want spending kind, category and reviewed 1", got)
	}
}

func TestPatchCashflowOverrideUnknownOrOutOfScopeRow(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()
	before := cashflowWriteDump(t, svc)

	for _, id := range []string{"tx-does-not-exist", cashflowWriteOutScope} {
		_, err := svc.PatchCashflowOverride(ctx, id, cashflowWriteParse(t, fmt.Sprintf(`{"category":%q}`, cat)))
		if !errors.Is(err, ErrCashflowTransactionNotFound) {
			t.Fatalf("id %s: err = %v, want ErrCashflowTransactionNotFound", id, err)
		}
	}
	if after := cashflowWriteDump(t, svc); after != before {
		t.Fatalf("override table changed on not found:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestPatchCashflowOverrideCommittedRowAcceptsSpendingCategory(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)

	item, err := svc.PatchCashflowOverride(context.Background(), cashflowWritePending, cashflowWriteParse(t, fmt.Sprintf(`{"category":%q}`, cat)))
	if err != nil {
		t.Fatalf("category on committed row: %v", err)
	}
	if item.Category != cat || item.Override == nil || item.Override.Category != cat {
		t.Fatalf("item = %+v, want category %q with override", item, cat)
	}
	if got, ok := cashflowWriteRead(t, svc, cashflowWritePending); !ok || got.Category != cat {
		t.Fatalf("stored %+v ok=%v, want category %q", got, ok, cat)
	}
}

func TestPatchCashflowOverrideReturnsUpdatedRow(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()

	item, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, fmt.Sprintf(`{"category":%q,"month_offset":1}`, cat)))
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	if item.ID != cashflowWriteSpendID || item.Category != cat || item.Bucket != string(bucketSpending) || item.EffectiveMonth == "" {
		t.Fatalf("item = %+v, want the patched row with category and bucket", item)
	}
	if item.Override == nil || item.Override.Category != cat || item.Override.MonthOffset == nil || *item.Override.MonthOffset != 1 || item.Override.Reviewed == nil || !*item.Override.Reviewed {
		t.Fatalf("override = %+v, want category, offset 1 and reviewed", item.Override)
	}

	item, err = svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"category":null,"month_offset":null,"reviewed":null}`))
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	if item.Override != nil {
		t.Fatalf("override = %+v after the row was cleared, want nil", item.Override)
	}
}

func TestParseCashflowOverridePatch(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		want    CashflowOverridePatch
		wantErr bool
	}{
		{name: "empty object sets nothing", body: `{}`},
		{name: "category value", body: `{"category":"x"}`, want: CashflowOverridePatch{Category: cashflowPatch[string]{Set: true, Value: "x"}}},
		{name: "category null", body: `{"category":null}`, want: CashflowOverridePatch{Category: cashflowPatch[string]{Set: true, Null: true}}},
		{name: "category wrong type", body: `{"category":1}`, wantErr: true},
		{name: "month_offset value", body: `{"month_offset":-1}`, want: CashflowOverridePatch{MonthOffset: cashflowPatch[int]{Set: true, Value: -1}}},
		{name: "month_offset null", body: `{"month_offset":null}`, want: CashflowOverridePatch{MonthOffset: cashflowPatch[int]{Set: true, Null: true}}},
		{name: "month_offset string", body: `{"month_offset":"1"}`, wantErr: true},
		{name: "month_offset fraction", body: `{"month_offset":1.5}`, wantErr: true},
		{name: "kind value", body: `{"kind":"move"}`, want: CashflowOverridePatch{Kind: cashflowPatch[string]{Set: true, Value: "move"}}},
		{name: "kind null", body: `{"kind":null}`, want: CashflowOverridePatch{Kind: cashflowPatch[string]{Set: true, Null: true}}},
		{name: "kind wrong type", body: `{"kind":true}`, wantErr: true},
		{name: "reviewed true", body: `{"reviewed":true}`, want: CashflowOverridePatch{Reviewed: cashflowPatch[bool]{Set: true, Value: true}}},
		{name: "reviewed false", body: `{"reviewed":false}`, want: CashflowOverridePatch{Reviewed: cashflowPatch[bool]{Set: true, Value: false}}},
		{name: "reviewed null", body: `{"reviewed":null}`, want: CashflowOverridePatch{Reviewed: cashflowPatch[bool]{Set: true, Null: true}}},
		{name: "reviewed wrong type", body: `{"reviewed":"true"}`, wantErr: true},
		{name: "unknown key", body: `{"amount":1}`, wantErr: true},
		{name: "array body", body: `[]`, wantErr: true},
		{name: "null body", body: `null`, wantErr: true},
		{name: "scalar body", body: `"category"`, wantErr: true},
		{name: "malformed json", body: `{"category":`, wantErr: true},
		{name: "trailing data", body: `{} {}`, wantErr: true},
		{name: "empty body", body: ``, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseCashflowOverridePatch([]byte(tc.body))
			if tc.wantErr {
				if !errors.Is(err, errOverrideBody) {
					t.Fatalf("err = %v, want errOverrideBody", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("patch = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func FuzzParseCashflowOverridePatch(f *testing.F) {
	for _, seed := range []string{`{}`, `{"category":"x","month_offset":1,"kind":null,"reviewed":true}`, `[]`, `null`, `{"month_offset":1.5}`, `{"x":`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body string) {
		p, err := ParseCashflowOverridePatch([]byte(body))
		if err != nil {
			if !errors.Is(err, errOverrideBody) {
				t.Fatalf("err = %v, want errOverrideBody", err)
			}
			return
		}
		if p.MonthOffset.Set && p.MonthOffset.Null && p.MonthOffset.Value != 0 {
			t.Fatalf("null offset carries a value: %+v", p.MonthOffset)
		}
	})
}

func intPtrEqual(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func strPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func ptrInt(v int) *int       { return &v }
func ptrStr(v string) *string { return &v }
