package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. The provider item and its accounts carry made-up ids, markers and descriptions.
const (
	readyItem       = "item-ready-0001"
	readyBankItem   = "item-bank-0002"
	readyDollarAcc  = "acc-usd-0001"
	readyCardAcc    = "acc-card-0001"
	readyBankAcc    = "acc-bank-0002"
	readyActivated  = "2026-12-01T00:00:00Z"
	readyNow        = "2026-12-24T12:00:00Z"
	readyEarlierRun = "2026-12-10T00:00:00Z"
)

// readyOpts changes one fake fixture per case; the zero value is the ready state.
type readyOpts struct {
	rsuType        string // "" means CREDIT
	rsuCurrencyBRL bool   // the RSU row is in reais, inside the dollar account
	rsuText        string // "" means the RSU marker text
	brokerText     string // "" means the broker marker text
	bankDay        string // "" means 2026-12-02
	lateDollar     bool   // a dollar row on 2026-12-20, with no rate within 7 days
	itemStatus     string // "" means UPDATED
	txNotUpdated   bool   // the item is UPDATED but its last execution did not collect transactions
	healthError    string
	noFullDollar   bool // the dollar account has no full fetch after activation
	noRSU          bool
	noBroker       bool
	noBank         bool
	cardNoFirst    bool // a provider account fetched in full, with no first-complete stamp
	unlisted       bool
	readyAt        string
	cardNoFetch    bool // a second provider account never completed its first fetch
	bankStatus     string
}

func seedReady(t *testing.T, o readyOpts) *Service {
	t.Helper()
	svc := newTestServiceWithConfig(t, config.Config{
		PluggyItemIDs: []string{readyItem, readyBankItem},
		Cashflow: config.CashflowConfig{
			ProviderItemID:        readyItem,
			ProviderRSUMarkers:    []string{"rsu vesting"},
			ProviderBrokerMarkers: []string{"broker transfer"},
		},
	})
	if o.unlisted {
		svc.Config.PluggyItemIDs = []string{readyBankItem}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := svc.DB.Exec(query, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	status := o.itemStatus
	if status == "" {
		status = providerItemUpdated
	}
	bankStatus := o.bankStatus
	if bankStatus == "" {
		bankStatus = providerItemUpdated
	}
	exec(`INSERT INTO cashflow_provider_activation(id, item_id, activated_at, ready_at) VALUES(1, ?, ?, ?)`,
		readyItem, readyActivated, nullIfEmpty(o.readyAt))
	transactionsUpdated := 0
	if status == providerItemUpdated && !o.txNotUpdated {
		transactionsUpdated = 1
	}
	exec(`INSERT INTO pluggy_items(item_id, status, health_error, checked_at, transactions_updated) VALUES(?, ?, ?, ?, ?)`, readyItem, status, o.healthError, readyNow, transactionsUpdated)
	exec(`INSERT INTO pluggy_items(item_id, status, checked_at) VALUES(?, ?, ?)`, readyBankItem, bankStatus, readyNow)
	fullAt := readyNow
	if o.noFullDollar {
		fullAt = "2026-11-30T00:00:00Z"
	}
	exec(`INSERT INTO accounts(id, item_id, type, currency, history_first_complete_at, history_complete_at, last_complete_fetch_at, synced_at) VALUES(?, ?, 'BANK', 'USD', ?, ?, ?, '2026-12-24T12:00:00Z')`,
		readyDollarAcc, readyItem, readyNow, fullAt, readyNow)
	if o.cardNoFetch {
		exec(`INSERT INTO accounts(id, item_id, type, currency, synced_at) VALUES(?, ?, 'CREDIT', 'BRL', '2026-12-24T12:00:00Z')`, readyCardAcc, readyItem)
	}
	if o.cardNoFirst {
		exec(`INSERT INTO accounts(id, item_id, type, currency, history_complete_at, last_complete_fetch_at, synced_at) VALUES(?, ?, 'CREDIT', 'BRL', ?, ?, '2026-12-24T12:00:00Z')`, readyCardAcc, readyItem, readyNow, readyNow)
	}
	exec(`INSERT INTO accounts(id, item_id, type, currency, history_first_complete_at, history_complete_at, last_complete_fetch_at, synced_at) VALUES(?, ?, 'BANK', 'BRL', ?, ?, ?, '2026-12-24T12:00:00Z')`,
		readyBankAcc, readyBankItem, readyNow, readyNow, readyNow)
	exec(`INSERT INTO fx_rates(date, currency, buy) VALUES('2026-12-05', 'USD', '5.10')`)

	rsuType, rsuText, brokerText := o.rsuType, o.rsuText, o.brokerText
	if rsuType == "" {
		rsuType = "CREDIT"
	}
	if rsuText == "" {
		rsuText = "Rsu Vesting"
	}
	if brokerText == "" {
		brokerText = "Broker Transfer"
	}
	bankDay := o.bankDay
	if bankDay == "" {
		bankDay = "2026-12-02"
	}
	if !o.noBank {
		insertReadyRow(t, svc, "tx-bank-1", readyBankAcc, bankDay, "Salary", "CREDIT")
	}
	if !o.noRSU {
		insertReadyRow(t, svc, "tx-rsu-1", readyDollarAcc, "2026-12-05", rsuText, rsuType)
		if o.rsuCurrencyBRL {
			exec(`UPDATE transactions SET currency = 'BRL' WHERE id = 'tx-rsu-1'`)
		}
	}
	if !o.noBroker {
		insertReadyRow(t, svc, "tx-broker-1", readyDollarAcc, "2026-12-06", brokerText, "DEBIT")
	}
	if o.lateDollar {
		insertReadyRow(t, svc, "tx-late-1", readyDollarAcc, "2026-12-20", "Card purchase", "DEBIT")
	}
	return svc
}

// insertReadyRow writes one fake transaction through the fixture helper, which owns the description prefix.
func insertReadyRow(t *testing.T, svc *Service, id, account, day, description, txType string) {
	t.Helper()
	if err := testfixture.InsertTransaction(t, svc.DB, testfixture.Row{
		ID: id, AccountID: account, Date: day, Description: testfixture.Description(description),
		Amount: 10, Type: txType, Status: "POSTED",
	}); err != nil {
		t.Fatalf("insert %s: %v", id, err)
	}
	// Rows of the dollar account are dollar rows; testfixture.Row has no currency field.
	if account == readyDollarAcc {
		if _, err := svc.DB.Exec(`UPDATE transactions SET currency = 'USD' WHERE id = ?`, id); err != nil {
			t.Fatalf("set currency of %s: %v", id, err)
		}
	}
}

func readyStamp(t *testing.T, svc *Service) string {
	t.Helper()
	var ready string
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COALESCE(ready_at, '') FROM cashflow_provider_activation WHERE id = 1`).Scan(&ready); err != nil {
		t.Fatalf("read ready_at: %v", err)
	}
	return ready
}

func TestProviderMarkerMatch(t *testing.T) {
	markers := []string{"rsu vesting", "  Aplicação  "}
	tests := []struct {
		name        string
		description string
		want        bool
	}{
		{name: "case folded", description: "RSU VESTING credit", want: true},
		{name: "accent folded in the stored text", description: "Aplicacao em fundo", want: true},
		{name: "accent folded in the marker", description: "APLICAÇÃO", want: true},
		{name: "no marker in the text", description: "Salary", want: false},
		{name: "blank description", description: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := providerMarkerMatch(tt.description, markers); got != tt.want {
				t.Errorf("providerMarkerMatch=%v, want %v", got, tt.want)
			}
		})
	}
	if providerMarkerMatch("anything at all", []string{"", "  "}) {
		t.Error("blank markers matched; an empty setting must never open the gate")
	}
}

func TestProviderRowMarkers(t *testing.T) {
	rsu := []string{"rsu vesting"}
	broker := []string{"broker transfer"}
	tests := []struct {
		name     string
		currency string
		txType   string
		text     string
		wantRSU  bool
		wantBrok bool
	}{
		{name: "dollar credit with RSU text", currency: "USD", txType: "CREDIT", text: "RSU Vesting", wantRSU: true},
		{name: "RSU text only on a debit", currency: "USD", txType: "DEBIT", text: "RSU Vesting"},
		{name: "RSU text on a reais credit", currency: "BRL", txType: "CREDIT", text: "RSU Vesting"},
		{name: "broker text on a dollar debit", currency: "USD", txType: "DEBIT", text: "Broker Transfer", wantBrok: true},
		{name: "broker text on a reais row", currency: "BRL", txType: "DEBIT", text: "Broker Transfer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := providerRSURow(tt.currency, tt.currency, tt.txType, tt.text, rsu); got != tt.wantRSU {
				t.Errorf("providerRSURow=%v, want %v", got, tt.wantRSU)
			}
			if got := providerBrokerRow(tt.currency, tt.currency, tt.text, broker); got != tt.wantBrok {
				t.Errorf("providerBrokerRow=%v, want %v", got, tt.wantBrok)
			}
		})
	}
}

func TestProviderReadyFactsConditions(t *testing.T) {
	full := providerReadyFacts{
		Accounts: 2, FirstComplete: true, FullAfterActivate: true, FetchedThisRun: true, ItemUpdated: true,
		RSUMatch: true, BrokerMatch: true, FirstBankMonth: "2026-12", FirstRowMonth: "2026-12",
	}
	tests := []struct {
		name   string
		mutate func(f *providerReadyFacts)
		want   bool
	}{
		{name: "every condition holds", mutate: func(f *providerReadyFacts) {}, want: true},
		{name: "first row in the first bank month", mutate: func(f *providerReadyFacts) { f.FirstRowMonth = "2026-11" }, want: true},
		{name: "no account", mutate: func(f *providerReadyFacts) { f.Accounts = 0 }},
		{name: "one account not fetched in this run", mutate: func(f *providerReadyFacts) { f.FetchedThisRun = false }},
		{name: "one account never completed", mutate: func(f *providerReadyFacts) { f.FirstComplete = false }},
		{name: "full fetch only before activation", mutate: func(f *providerReadyFacts) { f.FullAfterActivate = false }},
		{name: "no RSU match", mutate: func(f *providerReadyFacts) { f.RSUMatch = false }},
		{name: "no broker match", mutate: func(f *providerReadyFacts) { f.BrokerMatch = false }},
		{name: "rate missing", mutate: func(f *providerReadyFacts) { f.RatesMissing = 1 }},
		{name: "item still loading", mutate: func(f *providerReadyFacts) { f.ItemUpdated = false }},
		{name: "first row later than the first bank month", mutate: func(f *providerReadyFacts) { f.FirstRowMonth = "2026-12"; f.FirstBankMonth = "2026-11" }},
		{name: "no bank row", mutate: func(f *providerReadyFacts) { f.FirstBankMonth = "" }},
		{name: "no provider row", mutate: func(f *providerReadyFacts) { f.FirstRowMonth = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := full
			tt.mutate(&f)
			if got := f.ready(); got != tt.want {
				t.Errorf("ready=%v, want %v (facts %+v)", got, tt.want, f)
			}
		})
	}
}

func TestRecordProviderReadyCases(t *testing.T) {
	tests := []struct {
		name string
		opts readyOpts
		want bool // whether ready_at is written
	}{
		{name: "every condition holds", want: true},
		{name: "RSU text only on a debit", opts: readyOpts{rsuType: "DEBIT"}},
		{name: "no RSU row", opts: readyOpts{noRSU: true}},
		{name: "no broker row", opts: readyOpts{noBroker: true}},
		{name: "item still loading", opts: readyOpts{itemStatus: "UPDATING"}},
		{name: "updated item whose transactions did not update", opts: readyOpts{txNotUpdated: true}},
		{name: "item with a health error", opts: readyOpts{healthError: "unavailable"}},
		{name: "one account never completed a first fetch", opts: readyOpts{cardNoFetch: true}},
		{name: "one account with a full fetch but no first-complete stamp", opts: readyOpts{cardNoFirst: true}},
		{name: "full fetch before activation only", opts: readyOpts{noFullDollar: true}},
		{name: "a reais row in the dollar account is no RSU", opts: readyOpts{rsuType: "CREDIT", rsuCurrencyBRL: true}},
		{name: "first row later than the first bank month", opts: readyOpts{bankDay: "2026-11-02"}},
		{name: "dollar row with no rate in reach", opts: readyOpts{lateDollar: true}},
		{name: "no bank row", opts: readyOpts{noBank: true}},
		{name: "item not listed is never written", opts: readyOpts{unlisted: true}},
		{name: "another item failing does not stop the write", opts: readyOpts{bankStatus: "UPDATING"}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := seedReady(t, tt.opts)
			if err := svc.recordProviderReady(context.Background(), readyNow); err != nil {
				t.Fatalf("recordProviderReady: %v", err)
			}
			got := readyStamp(t, svc)
			if tt.want && got != readyNow {
				t.Errorf("ready_at=%q, want %q", got, readyNow)
			}
			if !tt.want && got != "" {
				t.Errorf("ready_at=%q, want none", got)
			}
		})
	}
}

func TestRecordProviderReadyKeepsFirstStamp(t *testing.T) {
	svc := seedReady(t, readyOpts{readyAt: readyEarlierRun})
	if err := svc.recordProviderReady(context.Background(), readyNow); err != nil {
		t.Fatalf("recordProviderReady: %v", err)
	}
	if got := readyStamp(t, svc); got != readyEarlierRun {
		t.Errorf("ready_at=%q, want the first stamp %q kept", got, readyEarlierRun)
	}
}
