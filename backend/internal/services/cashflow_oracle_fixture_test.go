package services

import (
	"context"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowOracleItem          = "oracle-item"
	cashflowOracleMarker        = "pocketx"
	cashflowOracleFirstComplete = "2026-01-01T00:00:00Z"
	cashflowOracleStamp         = "2026-12-01T00:00:00Z"
	cashflowOracleOverrideSQL   = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed) VALUES(?, ?, ?, ?, ?, 0)`
	cashflowOracleSourceSQL     = `UPDATE transactions SET source_class = ? WHERE id = ?`
)

// The clock sits in BRT, the zone the loader uses for "today".
var cashflowOracleToday = time.Date(2026, time.December, 15, 12, 0, 0, 0, snapshotLocation)

// Account keys used by the rows map to these ids. A key only creates its account when a row uses it.
var cashflowOracleAccounts = map[string]struct{ ID, Type string }{
	"a": {ID: "oracle-bank-a", Type: accountTypeBank},
	"b": {ID: "oracle-bank-b", Type: accountTypeBank},
	"c": {ID: "oracle-card-c", Type: accountTypeCredit},
}

// cashflowOracleOverride mirrors the owner's edit to one row. Nil fields are stored as NULL.
type cashflowOracleOverride struct {
	Category    string
	MonthOffset *int
	Kind        *string
}

// cashflowOracleRow is one fixture transaction. Cents is the signed amount as stored
// for a bank account. An empty Status means POSTED and an empty Desc means the ID.
type cashflowOracleRow struct {
	ID, Account, Date, Type, Status string
	Cents                           int64
	CategoryID, Source              string
	OwnFlag                         bool
	Desc                            string
	Override                        *cashflowOracleOverride
}

// cashflowOracleExpect is the hand-computed result for one row. Sub and Category are
// asserted only when their Checked flag is set.
type cashflowOracleExpect struct {
	Bucket          cashflowBucket
	Sub             string
	SubChecked      bool
	Category        string
	CategoryChecked bool
	Reason          string
	Month           string
	Cents           int64
}

// cashflowOracleDescription is the stored description: the fake prefix plus the short text.
func cashflowOracleDescription(r cashflowOracleRow) string {
	text := r.Desc
	if text == "" {
		text = r.ID
	}
	return testfixture.Description(text)
}

// cashflowOracleSeed builds a migrated temp database holding the rows of every list,
// with the oracle clock, one configured item and the liquidity marker.
func cashflowOracleSeed(t *testing.T, rowLists ...[]cashflowOracleRow) *Service {
	t.Helper()
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		PluggyItemIDs: []string{cashflowOracleItem},
		Cashflow:      config.CashflowConfig{LiquidityMarkers: []string{cashflowOracleMarker}},
	})
	svc.now = func() time.Time { return cashflowOracleToday }

	used := map[string]bool{}
	for _, rows := range rowLists {
		for _, r := range rows {
			used[r.Account] = true
		}
	}
	for _, key := range []string{"a", "b", "c"} {
		if !used[key] {
			continue
		}
		acc := cashflowOracleAccounts[key]
		_, err := svc.DB.ExecContext(context.Background(), `
			INSERT INTO accounts(id, item_id, type, subtype, synced_at, history_complete_at, history_first_complete_at)
			VALUES(?, ?, ?, '', ?, ?, ?)`, acc.ID, cashflowOracleItem, acc.Type, cashflowOracleStamp, cashflowOracleFirstComplete, cashflowOracleFirstComplete)
		if err != nil {
			t.Fatalf("seed oracle account %s: %v", acc.ID, err)
		}
	}
	for _, rows := range rowLists {
		for _, r := range rows {
			cashflowOracleInsert(t, svc, r)
		}
	}
	return svc
}

func cashflowOracleInsert(t *testing.T, svc *Service, r cashflowOracleRow) {
	t.Helper()
	acc, ok := cashflowOracleAccounts[r.Account]
	if !ok {
		t.Fatalf("row %s: unknown account key %q", r.ID, r.Account)
	}
	status := r.Status
	if status == "" {
		status = txStatusPosted
	}
	row := testfixture.Row{
		ID: r.ID, AccountID: acc.ID, Date: r.Date, Description: cashflowOracleDescription(r),
		Amount: float64(r.Cents) / 100, Type: r.Type, Status: status, PluggyCategoryID: r.CategoryID,
	}
	if r.OwnFlag {
		row.OwnTransfer = 1
	}
	if err := testfixture.InsertTransaction(t, svc.DB, row); err != nil {
		t.Fatalf("seed oracle transaction %s: %v", r.ID, err)
	}
	if r.Source != "" {
		if _, err := svc.DB.ExecContext(context.Background(), cashflowOracleSourceSQL, r.Source, r.ID); err != nil {
			t.Fatalf("set source_class on %s: %v", r.ID, err)
		}
	}
	if r.Override != nil {
		_, err := svc.DB.ExecContext(context.Background(), cashflowOracleOverrideSQL,
			r.ID, r.Override.Category, cashflowOracleStamp, r.Override.MonthOffset, r.Override.Kind)
		if err != nil {
			t.Fatalf("seed oracle override %s: %v", r.ID, err)
		}
	}
}

// cashflowOracleClassify loads the seeded rows through the real loader and classifies them.
func cashflowOracleClassify(t *testing.T, svc *Service) []cashflowClassified {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	return data.classifyAll()
}
