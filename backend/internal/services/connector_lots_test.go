package services

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// connectorStoredLot is a lot row. A nil number is stored as NULL.
type connectorStoredLot struct {
	id, item, name, status  string
	due, synced             string
	original, balance       *float64
	issue, grace            string
	issuer, rateType        string
	rate, fixed, tax, other *float64
}

// A healthy deposit of a configured connection, from the latest sync.
func connectorStored(name string, edit func(*connectorStoredLot)) connectorStoredLot {
	lot := connectorStoredLot{
		id: "id-" + name, item: "item-a", name: name, status: "ACTIVE",
		due: "2042-01-10", synced: "2041-03-15T10:01:00Z",
		original: connectorNum(100), balance: connectorNum(110),
	}
	if edit != nil {
		edit(&lot)
	}
	return lot
}

func connectorLotsService(t *testing.T, lots ...connectorStoredLot) *Service {
	t.Helper()
	svc := connectorSyncService(t)
	svc.Config.PluggyItemIDs = []string{"item-a", "item-skip"}
	svc.Config.Cashflow.ProviderItemID = "item-skip"
	for _, l := range lots {
		if _, err := svc.DB.Exec(`INSERT INTO fixed_income_lots(id, item_id, position_ticker, name, issuer,
			issue_date, due_date, grace_period_date, amount_original, amount, balance, taxes, taxes2,
			rate, rate_type, fixed_annual_rate, status, synced_at)
			VALUES(?, ?, 'TICKER', ?, ?, ?, ?, ?, ?, 999, ?, ?, ?, ?, ?, ?, ?, ?)`,
			l.id, l.item, l.name, l.issuer, l.issue, l.due, l.grace, l.original, l.balance, l.tax, l.other,
			l.rate, l.rateType, l.fixed, l.status, l.synced); err != nil {
			t.Fatal(err)
		}
	}
	return svc
}

func connectorReadLots(t *testing.T, svc *Service) []models.LotList {
	t.Helper()
	got, err := svc.FixedIncomeLots(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// connectorLotNames is the products of one group.
func connectorLotNames(t *testing.T, lists []models.LotList, group models.LotGroup) []string {
	t.Helper()
	for _, list := range lists {
		if list.Group == group {
			var names []string
			for _, lot := range list.Lots {
				names = append(names, lot.Product)
			}
			return names
		}
	}
	t.Fatalf("no group %q", group)
	return nil
}

func checkConnectorLotNames(t *testing.T, lists []models.LotList, group models.LotGroup, want ...string) {
	t.Helper()
	if got := connectorLotNames(t, lists, group); !slices.Equal(got, want) {
		t.Errorf("%s: got %v want %v", group, got, want)
	}
}

func connectorOneLot(t *testing.T, edit func(*connectorStoredLot)) models.FixedIncomeLot {
	t.Helper()
	lists := connectorReadLots(t, connectorLotsService(t, connectorStored("CDB", edit)))
	var all []models.FixedIncomeLot
	for _, list := range lists {
		all = append(all, list.Lots...)
	}
	if len(all) != 1 {
		t.Fatalf("got %d lots, want 1", len(all))
	}
	return all[0]
}

func checkConnectorDay(t *testing.T, name string, got *string, want string) {
	t.Helper()
	switch {
	case want == "":
		if got != nil {
			t.Errorf("%s: got %q want none", name, *got)
		}
	case got == nil:
		t.Errorf("%s: got none want %q", name, want)
	case *got != want:
		t.Errorf("%s: got %q want %q", name, *got, want)
	}
}

// The whole output is compared, so an id or a total across groups would show.
func TestConnectorLotsFallInFourGroupsWithNoTotal(t *testing.T) {
	svc := connectorLotsService(t,
		connectorStored("CDB", func(l *connectorStoredLot) {
			l.issuer, l.rateType = "Banco X", "CDI"
			l.rate, l.fixed, l.tax, l.other = connectorNum(102), connectorNum(1.5), connectorNum(2), connectorNum(0.5)
			l.issue, l.grace = "2040-01-10", "2041-06-01"
		}),
		connectorStored("LCI", func(l *connectorStoredLot) { l.status = "TOTAL_WITHDRAWAL" }),
		connectorStored("LCA", func(l *connectorStoredLot) { l.status = "PENDING" }),
		connectorStored("Old CDB", func(l *connectorStoredLot) { l.synced = "2041-03-14T10:01:00Z" }),
	)
	got, err := json.Marshal(connectorReadLots(t, svc))
	if err != nil {
		t.Fatal(err)
	}
	plain := func(name, status, seen string) string {
		return `{"product":"` + name + `","issuer":"","amount_applied":100,"current_balance":110,"zero_balance":false,` +
			`"rate":null,"index":"","fixed_annual_rate":null,"issue_date":null,"due_date":"2042-01-10",` +
			`"liquidity_date":null,"taxes":null,"other_taxes":null,"status":"` + status + `","last_seen":"` + seen + `"}`
	}
	want := `[{"group":"active","lots":[{"product":"CDB","issuer":"Banco X","amount_applied":100,"current_balance":110,` +
		`"zero_balance":false,"rate":102,"index":"CDI","fixed_annual_rate":1.5,"issue_date":"2040-01-10",` +
		`"due_date":"2042-01-10","liquidity_date":"2041-06-01","taxes":2,"other_taxes":0.5,"status":"active",` +
		`"last_seen":"2041-03-15"}]},` +
		`{"group":"active_no_due_date","lots":[]},` +
		`{"group":"withdrawn","lots":[` + plain("LCI", "withdrawn", "2041-03-15") + `]},` +
		`{"group":"other_status","lots":[` + plain("LCA", "other", "2041-03-15") + `]},` +
		`{"group":"not_in_latest_sync","lots":[` + plain("Old CDB", "active", "2041-03-14") + `]}]`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestConnectorLotsEmptyStatusIsActive(t *testing.T) {
	svc := connectorLotsService(t, connectorStored("CDB", func(l *connectorStoredLot) { l.status = "" }))
	lists := connectorReadLots(t, svc)
	checkConnectorLotNames(t, lists, models.LotsActive, "CDB")
	if lot := connectorOneLot(t, func(l *connectorStoredLot) { l.status = "" }); lot.Status != nil {
		t.Errorf("status: got %q want none", *lot.Status)
	}
}

func TestConnectorLotsPendingIsOther(t *testing.T) {
	svc := connectorLotsService(t, connectorStored("CDB", func(l *connectorStoredLot) { l.status = "pending" }))
	lists := connectorReadLots(t, svc)
	checkConnectorLotNames(t, lists, models.LotsOtherStatus, "CDB")
	checkConnectorLotNames(t, lists, models.LotsActive)
}

func TestConnectorLotsOfUnconfiguredConnectionAreAbsent(t *testing.T) {
	for _, item := range []string{"item-gone", "item-skip", ""} {
		t.Run(item, func(t *testing.T) {
			svc := connectorLotsService(t,
				connectorStored("CDB", nil),
				connectorStored("Gone", func(l *connectorStoredLot) { l.item = item }))
			lists := connectorReadLots(t, svc)
			checkConnectorLotNames(t, lists, models.LotsActive, "CDB")
			total := 0
			for _, list := range lists {
				total += len(list.Lots)
			}
			if total != 1 {
				t.Errorf("got %d lots, want 1", total)
			}
		})
	}
}

func TestConnectorLotsDueDatesEitherSideOfBrazilMidnight(t *testing.T) {
	for _, tc := range []struct{ stored, want string }{
		{"2041-05-10T02:59:00Z", "2041-05-09"},
		{"2041-05-10T03:00:00Z", "2041-05-10"},
		{"2041-05-10T02:59:00.000Z", "2041-05-09"},
		{"2041-05-10", "2041-05-10"},
	} {
		t.Run(tc.stored, func(t *testing.T) {
			lot := connectorOneLot(t, func(l *connectorStoredLot) { l.due, l.issue, l.grace = tc.stored, tc.stored, tc.stored })
			checkConnectorDay(t, "due", lot.DueDate, tc.want)
			checkConnectorDay(t, "issue", lot.IssueDate, tc.want)
			checkConnectorDay(t, "liquidity", lot.LiquidityDate, tc.want)
		})
	}
	lot := connectorOneLot(t, func(l *connectorStoredLot) { l.synced = "2041-03-15T02:59:00Z" })
	checkConnectorDay(t, "last seen", lot.LastSeen, "2041-03-14")
}

func TestConnectorLotsUnreadableDateIsNull(t *testing.T) {
	for _, stored := range []string{"", "soon", "2041-13-40", "10/05/2041"} {
		t.Run(stored, func(t *testing.T) {
			lot := connectorOneLot(t, func(l *connectorStoredLot) { l.due, l.issue, l.grace = stored, stored, stored })
			checkConnectorDay(t, "due", lot.DueDate, "")
			checkConnectorDay(t, "issue", lot.IssueDate, "")
			checkConnectorDay(t, "liquidity", lot.LiquidityDate, "")
		})
	}
}

func TestConnectorLotsDueInSixtyDaysIsPresentWithItsDate(t *testing.T) {
	svc := connectorLotsService(t, connectorStored("CDB", func(l *connectorStoredLot) { l.due = "2041-05-14T12:00:00Z" }))
	lists := connectorReadLots(t, svc)
	checkConnectorLotNames(t, lists, models.LotsActive, "CDB")
	checkConnectorDay(t, "due", lists[0].Lots[0].DueDate, "2041-05-14")
}

func TestConnectorLotsActiveWithNoDueDateAreApart(t *testing.T) {
	svc := connectorLotsService(t,
		connectorStored("CDB", nil),
		connectorStored("Open", func(l *connectorStoredLot) { l.due = "" }),
		connectorStored("Unread", func(l *connectorStoredLot) { l.due = "soon" }))
	lists := connectorReadLots(t, svc)
	checkConnectorLotNames(t, lists, models.LotsActive, "CDB")
	checkConnectorLotNames(t, lists, models.LotsActiveNoDueDate, "Open", "Unread")
}

func TestConnectorLotsMissingAmountsAreNull(t *testing.T) {
	lot := connectorOneLot(t, func(l *connectorStoredLot) { l.original, l.balance = nil, nil })
	for name, got := range map[string]*float64{
		"applied": lot.AmountApplied, "balance": lot.CurrentBalance, "rate": lot.Rate,
		"fixed rate": lot.FixedAnnualRate, "taxes": lot.Taxes, "other taxes": lot.OtherTaxes,
	} {
		if got != nil {
			t.Errorf("%s: got %v want none", name, *got)
		}
	}
	if lot.ZeroBalance {
		t.Error("a missing balance was flagged as zero")
	}
}

func TestConnectorLotsZeroBalanceIsFlagged(t *testing.T) {
	lot := connectorOneLot(t, func(l *connectorStoredLot) { l.balance = connectorNum(0) })
	if !lot.ZeroBalance || lot.CurrentBalance == nil || *lot.CurrentBalance != 0 {
		t.Errorf("got balance %v flag %v, want 0 flagged", lot.CurrentBalance, lot.ZeroBalance)
	}
}

func TestConnectorLotsAreInDueDateOrder(t *testing.T) {
	svc := connectorLotsService(t,
		connectorStored("A", func(l *connectorStoredLot) { l.due = "2043-01-01" }),
		connectorStored("B", func(l *connectorStoredLot) { l.due = "2042-01-01" }))
	checkConnectorLotNames(t, connectorReadLots(t, svc), models.LotsActive, "B", "A")
}

func TestConnectorLotsNotSeenWinsOverStatusAndDueDate(t *testing.T) {
	for _, tc := range []struct{ name, status, due string }{
		{"withdrawn", "TOTAL_WITHDRAWAL", "2042-01-10"},
		{"pending", "PENDING", "2042-01-10"},
		{"empty status", "", "2042-01-10"},
		{"no due date", "ACTIVE", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := connectorLotsService(t,
				connectorStored("CDB", nil),
				connectorStored("Old", func(l *connectorStoredLot) {
					l.status, l.due, l.synced = tc.status, tc.due, "2041-03-14T10:01:00Z"
				}))
			lists := connectorReadLots(t, svc)
			checkConnectorLotNames(t, lists, models.LotsNotInLatestSync, "Old")
			checkConnectorLotNames(t, lists, models.LotsActive, "CDB")
			checkConnectorLotNames(t, lists, models.LotsActiveNoDueDate)
			checkConnectorLotNames(t, lists, models.LotsWithdrawn)
			checkConnectorLotNames(t, lists, models.LotsOtherStatus)
		})
	}
}

func TestConnectorLotsWithdrawnInAnyCase(t *testing.T) {
	svc := connectorLotsService(t, connectorStored("CDB", func(l *connectorStoredLot) { l.status = "total_withdrawal" }))
	checkConnectorLotNames(t, connectorReadLots(t, svc), models.LotsWithdrawn, "CDB")
	lot := connectorOneLot(t, func(l *connectorStoredLot) { l.status = "total_withdrawal" })
	if lot.Status == nil || *lot.Status != models.LotWithdrawn {
		t.Errorf("status: got %v want %q", lot.Status, models.LotWithdrawn)
	}
}
