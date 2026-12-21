package services

import (
	"context"
	"reflect"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowLoadItem      = "item-1"
	cashflowLoadOtherItem = "item-2"
	cashflowLoadBankID    = "fake-acc-bank"
	cashflowLoadCardID    = "fake-acc-card"
)

func cashflowLoadService(t *testing.T, items []string, markers []string) *Service {
	t.Helper()
	return newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		PluggyItemIDs: items,
		Cashflow:      config.CashflowConfig{LiquidityMarkers: markers},
	})
}

func cashflowLoadAccount(t *testing.T, svc *Service, id, item, accountType, subtype string, complete, first any) {
	t.Helper()
	_, err := svc.DB.ExecContext(context.Background(), `
		INSERT INTO accounts(id, item_id, type, subtype, synced_at, history_complete_at, history_first_complete_at)
		VALUES(?, ?, ?, ?, '2026-12-01T00:00:00Z', ?, ?)`, id, item, accountType, subtype, complete, first)
	if err != nil {
		t.Fatalf("seed account %s: %v", id, err)
	}
}

func cashflowLoadTx(t *testing.T, svc *Service, r testfixture.Row, sourceClass string) {
	t.Helper()
	if err := testfixture.InsertTransaction(t, svc.DB, r); err != nil {
		t.Fatalf("seed transaction %s: %v", r.ID, err)
	}
	if sourceClass == "" {
		return
	}
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE transactions SET source_class = ? WHERE id = ?`, sourceClass, r.ID); err != nil {
		t.Fatalf("set source_class on %s: %v", r.ID, err)
	}
}

func cashflowLoadMust(t *testing.T, svc *Service) cashflowData {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	return data
}

func cashflowLoadFloat(v float64) *float64 { return &v }

func TestLoadCashflowReturnsEachInScopeTransactionOnce(t *testing.T) {
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
	cashflowLoadAccount(t, svc, cashflowLoadCardID, cashflowLoadItem, "CREDIT", "CREDIT_CARD", nil, nil)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-bank", AccountID: cashflowLoadBankID, Date: "2026-12-10",
		Description: testfixture.Description("bank debit"), Amount: -12.5, Type: "DEBIT", Status: "POSTED",
		PluggyCategoryID: "fake-cat-spend",
	}, "provider_out")
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-card", AccountID: cashflowLoadCardID, Date: "2026-12-11",
		Description: testfixture.Description("card purchase"), Amount: 80.25, AmountAccountCurrency: cashflowLoadFloat(79), Type: "DEBIT", Status: "POSTED",
		PluggyCategoryID: "fake-cat-card", OwnTransfer: 1,
	}, "")

	data := cashflowLoadMust(t, svc)
	if len(data.Inputs) != 2 {
		t.Fatalf("len(Inputs) = %d, want 2", len(data.Inputs))
	}
	seen := map[string]int{}
	for _, in := range data.Inputs {
		seen[in.Row.ID]++
		switch in.Row.ID {
		case "fake-tx-bank":
			if in.AccountType != "BANK" || in.Row.SourceClass != "provider_out" || in.Row.OwnTransfer {
				t.Errorf("bank input = type %q source %q own %v", in.AccountType, in.Row.SourceClass, in.Row.OwnTransfer)
			}
			if in.Row.PluggyCategoryID != "fake-cat-spend" || in.Row.Amount != -12.5 || in.Row.AmountAccountCurrency != nil {
				t.Errorf("bank input fields = cat %q amount %v acct %v", in.Row.PluggyCategoryID, in.Row.Amount, in.Row.AmountAccountCurrency)
			}
		case "fake-tx-card":
			if in.AccountType != "CREDIT" || !in.Row.OwnTransfer || in.Row.PluggyCategoryID != "fake-cat-card" {
				t.Errorf("card input = type %q own %v cat %q", in.AccountType, in.Row.OwnTransfer, in.Row.PluggyCategoryID)
			}
			if in.Row.AmountAccountCurrency == nil || *in.Row.AmountAccountCurrency != 79 || in.Row.Amount != 80.25 {
				t.Errorf("card amounts = %v / %v, want 80.25 / 79", in.Row.Amount, in.Row.AmountAccountCurrency)
			}
		}
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("transaction %s returned %d times, want 1", id, n)
		}
	}
}

func TestLoadCashflowScopeFollowsConfiguredItems(t *testing.T) {
	tests := []struct {
		name      string
		items     []string
		wantRows  int
		wantEmpty bool
	}{
		{name: "configured item only", items: []string{cashflowLoadItem}, wantRows: 1},
		{name: "empty item list returns nothing", items: nil, wantRows: 0, wantEmpty: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := cashflowLoadService(t, tt.items, nil)
			cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
			cashflowLoadAccount(t, svc, "fake-acc-other", cashflowLoadOtherItem, "BANK", "", nil, nil)
			cashflowLoadTx(t, svc, testfixture.Row{
				ID: "fake-tx-in", AccountID: cashflowLoadBankID, Date: "2026-12-10",
				Description: testfixture.Description("in scope"), Amount: -1, Type: "DEBIT", Status: "POSTED",
			}, "")
			cashflowLoadTx(t, svc, testfixture.Row{
				ID: "fake-tx-out", AccountID: "fake-acc-other", Date: "2026-12-10",
				Description: testfixture.Description("other item"), Amount: -2, Type: "DEBIT", Status: "POSTED",
			}, "")

			data := cashflowLoadMust(t, svc)
			if len(data.Inputs) != tt.wantRows {
				t.Fatalf("len(Inputs) = %d, want %d", len(data.Inputs), tt.wantRows)
			}
			for _, in := range data.Inputs {
				if in.Row.ID == "fake-tx-out" {
					t.Errorf("transaction of an unconfigured item was returned")
				}
			}
			if tt.wantEmpty && (len(data.Accounts) != 0 || len(data.Inputs) != 0) {
				t.Errorf("accounts=%d inputs=%d, want both 0", len(data.Accounts), len(data.Inputs))
			}
		})
	}
}

func TestLoadCashflowTwoConfiguredItemsBothReturned(t *testing.T) {
	svc := cashflowLoadService(t, []string{cashflowLoadItem, cashflowLoadOtherItem}, nil)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
	cashflowLoadAccount(t, svc, "fake-acc-other", cashflowLoadOtherItem, "BANK", "", nil, nil)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-first-item", AccountID: cashflowLoadBankID, Date: "2026-12-10",
		Description: testfixture.Description("first item"), Amount: -1, Type: "DEBIT", Status: "POSTED",
	}, "")
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-second-item", AccountID: "fake-acc-other", Date: "2026-12-11",
		Description: testfixture.Description("second item"), Amount: -2, Type: "DEBIT", Status: "POSTED",
	}, "")

	data := cashflowLoadMust(t, svc)
	if len(data.Accounts) != 2 {
		t.Errorf("len(Accounts) = %d, want 2", len(data.Accounts))
	}
	seen := map[string]bool{}
	for _, in := range data.Inputs {
		seen[in.Row.ID] = true
	}
	for _, id := range []string{"fake-tx-first-item", "fake-tx-second-item"} {
		if !seen[id] {
			t.Errorf("transaction %s missing from Inputs", id)
		}
	}
	if len(data.Inputs) != 2 {
		t.Errorf("len(Inputs) = %d, want 2", len(data.Inputs))
	}
}

func TestLoadCashflowOverrideFields(t *testing.T) {
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
	for _, id := range []string{"fake-tx-full", "fake-tx-unset", "fake-tx-none"} {
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: id, AccountID: cashflowLoadBankID, Date: "2026-12-10",
			Description: testfixture.Description(id), Amount: -3, Type: "DEBIT", Status: "POSTED",
		}, "")
	}
	if _, err := svc.DB.ExecContext(context.Background(), `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed) VALUES('fake-tx-full', 'Travel', '2026-12-01T00:00:00Z', -1, 'income', 1)`); err != nil {
		t.Fatalf("seed full override: %v", err)
	}
	if _, err := svc.DB.ExecContext(context.Background(), `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed) VALUES('fake-tx-unset', '', '2026-12-01T00:00:00Z', NULL, NULL, 0)`); err != nil {
		t.Fatalf("seed unset override: %v", err)
	}

	data := cashflowLoadMust(t, svc)
	byID := map[string]cashflowInput{}
	for _, in := range data.Inputs {
		byID[in.Row.ID] = in
	}

	full := byID["fake-tx-full"]
	if full.Override == nil {
		t.Fatal("fake-tx-full Override is nil, want an override")
	}
	if full.Override.Category != "Travel" {
		t.Errorf("Category = %q, want Travel", full.Override.Category)
	}
	if full.Override.MonthOffset == nil || *full.Override.MonthOffset != -1 {
		t.Errorf("MonthOffset = %v, want -1", full.Override.MonthOffset)
	}
	if full.Override.Kind == nil || *full.Override.Kind != "income" {
		t.Errorf("Kind = %v, want income", full.Override.Kind)
	}
	if full.Override.Reviewed == nil || !*full.Override.Reviewed {
		t.Errorf("Reviewed = %v, want true", full.Override.Reviewed)
	}

	unset := byID["fake-tx-unset"]
	if unset.Override == nil {
		t.Fatal("fake-tx-unset Override is nil, want an override with empty category")
	}
	if unset.Override.Category != "" || unset.Override.MonthOffset != nil || unset.Override.Kind != nil {
		t.Errorf("unset override = %+v, want empty category, nil offset and kind", unset.Override)
	}
	if unset.Override.Reviewed == nil || *unset.Override.Reviewed {
		t.Errorf("unset Reviewed = %v, want false (stored 0)", unset.Override.Reviewed)
	}

	if none := byID["fake-tx-none"]; none.Override != nil {
		t.Errorf("fake-tx-none Override = %+v, want nil", none.Override)
	}
}

func TestLoadCashflowClassMap(t *testing.T) {
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
	if _, err := svc.DB.ExecContext(context.Background(), `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES('fake-cat-food', 'spending', 'Food'), ('fake-cat-card-pay', 'card_payment', '')`); err != nil {
		t.Fatalf("seed class map: %v", err)
	}
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-map", AccountID: cashflowLoadBankID, Date: "2026-12-10",
		Description: testfixture.Description("map"), Amount: -1, Type: "DEBIT", Status: "POSTED",
		PluggyCategoryID: "fake-cat-food",
	}, "")

	data := cashflowLoadMust(t, svc)
	if got, want := data.Classes["fake-cat-food"], (cashflowClassEntry{Class: "spending", Category: "Food"}); got != want {
		t.Errorf("Classes[fake-cat-food] = %+v, want %+v", got, want)
	}
	if got, want := data.Classes["fake-cat-card-pay"], (cashflowClassEntry{Class: "card_payment"}); got != want {
		t.Errorf("Classes[fake-cat-card-pay] = %+v, want %+v", got, want)
	}
	if _, ok := data.Classes["fake-cat-missing"]; ok {
		t.Error("Classes contains an id that is not in cashflow_category_map")
	}
	if len(data.Inputs) != 1 {
		t.Fatalf("len(Inputs) = %d, want 1", len(data.Inputs))
	}
	if !reflect.DeepEqual(data.Inputs[0].Classes, data.Classes) {
		t.Errorf("input Classes differ from data Classes")
	}
}

func TestLoadCashflowTodayIsBRTDay(t *testing.T) {
	tests := []struct {
		name  string
		clock time.Time
		want  string
	}{
		{name: "UTC day ahead of BRT", clock: time.Date(2026, 12, 21, 2, 30, 0, 0, time.UTC), want: "2026-12-20"},
		{name: "BRT midnight is the same day", clock: time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC), want: "2026-12-21"},
		{name: "midday is the same day in both", clock: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC), want: "2026-12-21"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := cashflowLoadService(t, []string{cashflowLoadItem}, []string{"fake-liquidity"})
			txWindowClock(svc, tt.clock)
			cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
			cashflowLoadTx(t, svc, testfixture.Row{
				ID: "fake-tx-clock", AccountID: cashflowLoadBankID, Date: "2026-12-20",
				Description: testfixture.Description("clock"), Amount: -1, Type: "DEBIT", Status: "PENDING",
			}, "")

			data := cashflowLoadMust(t, svc)
			if data.Today != tt.want {
				t.Errorf("Today = %q, want %q", data.Today, tt.want)
			}
			if len(data.Inputs) != 1 {
				t.Fatalf("len(Inputs) = %d, want 1", len(data.Inputs))
			}
			if data.Inputs[0].Today != tt.want {
				t.Errorf("input Today = %q, want %q", data.Inputs[0].Today, tt.want)
			}
		})
	}
}

func TestLoadCashflowMarkersFromConfig(t *testing.T) {
	markers := []string{"fake-liquidity", "fake-reserve"}
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, markers)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-marker", AccountID: cashflowLoadBankID, Date: "2026-12-10",
		Description: testfixture.Description("marker"), Amount: -1, Type: "DEBIT", Status: "POSTED",
	}, "")

	data := cashflowLoadMust(t, svc)
	if !reflect.DeepEqual(data.Markers, markers) {
		t.Errorf("Markers = %v, want %v", data.Markers, markers)
	}
	if len(data.Inputs) != 1 || !reflect.DeepEqual(data.Inputs[0].Markers, markers) {
		t.Errorf("input Markers differ from config")
	}
}

func TestLoadCashflowAccountSummaries(t *testing.T) {
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
	cashflowLoadAccount(t, svc, cashflowLoadCardID, cashflowLoadItem, "CREDIT", "CREDIT_CARD",
		"2026-12-01T00:00:00Z", "2026-11-01T00:00:00Z")
	cashflowLoadAccount(t, svc, "fake-acc-other", cashflowLoadOtherItem, "BANK", "", nil, nil)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-card-late", AccountID: cashflowLoadCardID, Date: "2026-12-03",
		Description: testfixture.Description("late"), Amount: 1, Type: "DEBIT", Status: "POSTED",
	}, "")
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-card-early", AccountID: cashflowLoadCardID, Date: "2026-11-05",
		Description: testfixture.Description("early"), Amount: 2, Type: "DEBIT", Status: "POSTED",
	}, "")

	data := cashflowLoadMust(t, svc)
	want := []cashflowAccount{
		{ID: cashflowLoadBankID, Type: "BANK"},
		{
			ID: cashflowLoadCardID, Type: "CREDIT", Subtype: "CREDIT_CARD",
			HistoryCompleteAt: "2026-12-01T00:00:00Z", HistoryFirstCompleteAt: "2026-11-01T00:00:00Z",
			FirstDate: "2026-11-05", TxCount: 2,
		},
	}
	if !reflect.DeepEqual(data.Accounts, want) {
		t.Errorf("Accounts = %+v\nwant %+v", data.Accounts, want)
	}
}

func TestClassifyAllOrdersByDateThenID(t *testing.T) {
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
	for _, r := range []testfixture.Row{
		{ID: "fake-tx-b", Date: "2026-12-10"},
		{ID: "fake-tx-a", Date: "2026-12-10"},
		{ID: "fake-tx-0", Date: "2026-12-01"},
	} {
		r.AccountID = cashflowLoadBankID
		r.Description = testfixture.Description(r.ID)
		r.Amount = -1
		r.Type = "DEBIT"
		r.Status = "POSTED"
		cashflowLoadTx(t, svc, r, "")
	}

	got := cashflowLoadMust(t, svc).classifyAll()
	wantIDs := []string{"fake-tx-0", "fake-tx-a", "fake-tx-b"}
	if len(got) != len(wantIDs) {
		t.Fatalf("len(classifyAll) = %d, want %d", len(got), len(wantIDs))
	}
	for i, c := range got {
		if c.Input.Row.ID != wantIDs[i] {
			t.Errorf("position %d = %s, want %s", i, c.Input.Row.ID, wantIDs[i])
		}
		if want := classifyCashflow(c.Input); !reflect.DeepEqual(c.Result, want) {
			t.Errorf("result for %s = %+v, want %+v", c.Input.Row.ID, c.Result, want)
		}
	}
}
