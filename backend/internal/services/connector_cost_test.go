package services

import (
	"context"
	"math"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

type connectorCostPosition struct {
	ticker, assetType, source string
	quantity, avg             float64
	manual                    bool
}

// connectorCostLot is a lot row. A nil number is stored as NULL.
type connectorCostLot struct {
	ticker, item, status      string
	original, amount, balance *float64
	syncedAt                  string
}

func connectorNum(v float64) *float64 { return &v }

const (
	connectorLatestSync = "2041-03-15T10:01:00Z"
	connectorOlderSync  = "2041-03-14T10:01:00Z"
)

// A healthy lot of the CDB position, worth original.
func connectorDeposit(original float64) connectorCostLot {
	return connectorCostLot{"CDB", "item-a", "ACTIVE", connectorNum(original), connectorNum(original), connectorNum(original + 20), connectorLatestSync}
}

func connectorEdit(lot connectorCostLot, edit func(*connectorCostLot)) connectorCostLot {
	edit(&lot)
	return lot
}

// The last completed investment sync started at 2041-03-15T10:00:00Z. item-skip is the
// connection the investment sync leaves out.
func connectorCostService(t *testing.T) *Service {
	t.Helper()
	svc := connectorSyncService(t)
	svc.Config.PluggyItemIDs = []string{"item-a", "item-b", "item-skip"}
	svc.Config.Cashflow.ProviderItemID = "item-skip"
	connectorJob(t, svc, connectorPluggySource, "completed", "2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z")
	return svc
}

func connectorInsertPosition(t *testing.T, svc *Service, p connectorCostPosition) {
	t.Helper()
	res, err := svc.DB.Exec(`INSERT INTO assets(ticker, asset_type, currency) VALUES(?, ?, 'BRL')`, p.ticker, p.assetType)
	if err != nil {
		t.Fatal(err)
	}
	assetID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	var manual *float64
	if p.manual {
		manual = &p.avg
	}
	if _, err := svc.DB.Exec(`INSERT INTO positions(user_id, asset_id, quantity, avg_price, avg_price_manual, source, last_updated) VALUES(1, ?, ?, ?, ?, ?, ?)`,
		assetID, p.quantity, p.avg, manual, p.source, "2041-03-15T10:00:30Z"); err != nil {
		t.Fatal(err)
	}
}

func connectorInsertLots(t *testing.T, svc *Service, lots []connectorCostLot) {
	t.Helper()
	for i, l := range lots {
		if _, err := svc.DB.Exec(`INSERT INTO fixed_income_lots(id, item_id, position_ticker, status, amount_original, amount, balance, synced_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			i, l.item, l.ticker, l.status, l.original, l.amount, l.balance, l.syncedAt); err != nil {
			t.Fatal(err)
		}
	}
}

func checkConnectorCost(t *testing.T, svc *Service, wantCost float64, wantReason models.CostReason) {
	t.Helper()
	ctx := context.Background()
	rows, err := svc.readPositionRows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.positionCosts(ctx, rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d costs, want 1", len(got))
	}
	if got[0].Reason != wantReason {
		t.Errorf("reason: got %q want %q", got[0].Reason, wantReason)
	}
	switch {
	case wantReason != models.CostReal:
		if got[0].Amount != nil {
			t.Errorf("cost: got %v want none", *got[0].Amount)
		}
	case got[0].Amount == nil:
		t.Errorf("cost: got none want %v", wantCost)
	case math.Abs(*got[0].Amount-wantCost) > 1e-6:
		t.Errorf("cost: got %v want %v", *got[0].Amount, wantCost)
	}
}

func TestConnectorPositionCost(t *testing.T) {
	cdb := func(avg float64) connectorCostPosition {
		return connectorCostPosition{"CDB", "fixed_income", "pluggy", 1, avg, false}
	}
	equity := func(assetType string) connectorCostPosition {
		return connectorCostPosition{"XPTO3", assetType, "pluggy", 10, 25, false}
	}
	ibkr := func(quantity, avg float64) connectorCostPosition {
		return connectorCostPosition{"VTX", "international_etf", "ibkr", quantity, avg, false}
	}
	bond := connectorCostPosition{"TDSELIC2041", "government_bond", "pluggy", 0.77, 11688.311688, false}
	bondLot := func(original float64) connectorCostLot {
		return connectorEdit(connectorDeposit(original), func(l *connectorCostLot) { l.ticker = "TDSELIC2041" })
	}
	deposit := connectorDeposit(1000)
	with := func(edit func(*connectorCostLot)) []connectorCostLot {
		return []connectorCostLot{connectorEdit(connectorDeposit(1000), edit)}
	}
	// A lot that must not count, next to a good one: its amounts, present or missing, change nothing.
	beside := func(missing bool, edit func(*connectorCostLot)) []connectorCostLot {
		other := connectorEdit(connectorDeposit(700), edit)
		if missing {
			other.original = nil
		}
		return []connectorCostLot{deposit, other}
	}
	unconfigured := func(l *connectorCostLot) { l.item = "item-gone" }
	skipped := func(l *connectorCostLot) { l.item = "item-skip" }
	finished := func(l *connectorCostLot) { l.syncedAt = connectorOlderSync }
	withdrawn := func(l *connectorCostLot) { l.status = "TOTAL_WITHDRAWAL" }
	pending := func(l *connectorCostLot) { l.status = "PENDING" }
	empty := func(l *connectorCostLot) { l.amount, l.balance = nil, connectorNum(0) }
	zeroed := func(l *connectorCostLot) { l.amount, l.balance = connectorNum(0), nil }

	cases := []struct {
		name     string
		position connectorCostPosition
		lots     []connectorCostLot
		cost     float64
		reason   models.CostReason
	}{
		{"untyped stock", equity("stock"), nil, 0, models.CostNotReported},
		{"untyped FII", equity("fii"), nil, 0, models.CostNotReported},
		{"untyped ETF", equity("etf"), nil, 0, models.CostNotReported},
		{"untyped BDR", equity("bdr"), nil, 0, models.CostNotReported},
		{"untyped fund", equity("fund"), nil, 0, models.CostNotReported},
		{"stock with a lot of its ticker", equity("stock"), with(func(l *connectorCostLot) { l.ticker, l.original = "XPTO3", connectorNum(250) }), 0, models.CostNotReported},
		{"typed stock", connectorCostPosition{"XPTO3", "stock", "pluggy", 10, 25, true}, nil, 250, models.CostReal},
		{"typed fund", connectorCostPosition{"XPTO3", "fund", "pluggy", 3, 7, true}, nil, 21, models.CostReal},
		{"typed fixed income ignores the sum", connectorCostPosition{"CDB", "fixed_income", "pluggy", 1, 900, true}, []connectorCostLot{deposit}, 900, models.CostReal},
		{"IBKR with a cost", ibkr(4, 50.5), nil, 202, models.CostReal},
		{"IBKR cost of 0", ibkr(4, 0), nil, 0, models.CostMissingFromBroker},
		{"IBKR cost below 0", ibkr(-4, 50), nil, 0, models.CostMissingFromBroker},
		{"broker type from another source", connectorCostPosition{"VTX", "international_etf", "pluggy", 4, 50, false}, nil, 0, models.CostNotReported},
		{"typed IBKR with no broker cost", connectorCostPosition{"VTX", "international_etf", "ibkr", 4, 12, true}, nil, 48, models.CostReal},

		{"one deposit", cdb(1000), []connectorCostLot{deposit}, 1000, models.CostReal},
		{"no lot stored at all", cdb(1000), nil, 0, models.CostDepositsOutdated},
		{"no lot of this position", cdb(1000), with(func(l *connectorCostLot) { l.ticker = "LCI" }), 0, models.CostNoDeposit},
		{"Tesouro with no lot", bond, []connectorCostLot{deposit}, 0, models.CostNoDeposit},
		{"one lot missing its original amount", cdb(1000), []connectorCostLot{deposit, connectorEdit(deposit, func(l *connectorCostLot) { l.original = nil })}, 0, models.CostDepositNoAmount},
		{"original amount of 0", cdb(1000), []connectorCostLot{deposit, connectorDeposit(0)}, 0, models.CostDepositNoAmount},
		{"negative original amount", cdb(1000), []connectorCostLot{connectorDeposit(1500), connectorEdit(deposit, func(l *connectorCostLot) { l.original = connectorNum(-500) })}, 0, models.CostDepositNoAmount},
		{"empty status, no original amount", cdb(1000), with(func(l *connectorCostLot) { l.status, l.original = "", nil }), 0, models.CostDepositNoAmount},
		{"empty status, original amount", cdb(1000), with(func(l *connectorCostLot) { l.status = "" }), 1000, models.CostReal},
		{"active in lower case", cdb(1000), with(func(l *connectorCostLot) { l.status = "active" }), 1000, models.CostReal},
		{"second configured connection", cdb(1000), with(func(l *connectorCostLot) { l.item = "item-b" }), 1000, models.CostReal},

		{"mixed, no-id investment with no original amount", cdb(1520), []connectorCostLot{deposit}, 0, models.CostDepositsDoNotAddUp},
		{"mixed, no-id investment with an original amount", cdb(1500), []connectorCostLot{deposit}, 0, models.CostDepositsDoNotAddUp},
		{"deposits above the position", cdb(900), []connectorCostLot{deposit}, 0, models.CostDepositsDoNotAddUp},
		{"several lots, rounded average", cdb(1000.000001), []connectorCostLot{connectorDeposit(333.3333336), connectorDeposit(333.3333336), connectorDeposit(333.3333336)}, 1000.000001, models.CostReal},
		{"Tesouro, fractional quantity", bond, []connectorCostLot{bondLot(4000), bondLot(5000)}, 8999.99999976, models.CostReal},
		{"centavo just inside", cdb(100), []connectorCostLot{connectorDeposit(100.0099)}, 100, models.CostReal},
		{"centavo just outside", cdb(100), []connectorCostLot{connectorDeposit(100.0101)}, 0, models.CostDepositsDoNotAddUp},
		{"quantity tolerance just inside, above", connectorCostPosition{"CDB", "government_bond", "pluggy", 1000, 10, false}, []connectorCostLot{connectorDeposit(10000.0109)}, 10000, models.CostReal},
		{"quantity tolerance just outside, above", connectorCostPosition{"CDB", "government_bond", "pluggy", 1000, 10, false}, []connectorCostLot{connectorDeposit(10000.0111)}, 0, models.CostDepositsDoNotAddUp},
		{"quantity tolerance just inside, below", connectorCostPosition{"CDB", "government_bond", "pluggy", 1000, 10, false}, []connectorCostLot{connectorDeposit(9999.9891)}, 10000, models.CostReal},
		{"quantity tolerance just outside, below", connectorCostPosition{"CDB", "government_bond", "pluggy", 1000, 10, false}, []connectorCostLot{connectorDeposit(9999.9889)}, 0, models.CostDepositsDoNotAddUp},

		{"extra lot with no balance and no amount", cdb(1000), beside(true, empty), 1000, models.CostReal},
		{"extra empty lot with an original amount", cdb(1000), beside(false, zeroed), 1000, models.CostReal},
		{"only an empty lot", cdb(1000), with(empty), 0, models.CostNoDeposit},
		{"balance alone keeps a lot", cdb(1000), with(func(l *connectorCostLot) { l.amount = nil }), 1000, models.CostReal},
		{"amount alone keeps a lot", cdb(1000), with(func(l *connectorCostLot) { l.balance = connectorNum(0) }), 1000, models.CostReal},
		{"Tesouro lot with no balance still counts", bond, []connectorCostLot{connectorEdit(bondLot(9000), empty)}, 8999.99999976, models.CostReal},

		{"unconfigured connection", cdb(1000), beside(false, unconfigured), 1000, models.CostReal},
		{"unconfigured connection, no original", cdb(1000), beside(true, unconfigured), 1000, models.CostReal},
		{"skipped connection", cdb(1000), beside(false, skipped), 1000, models.CostReal},
		{"skipped connection, no original", cdb(1000), beside(true, skipped), 1000, models.CostReal},
		{"finished deposit still active", cdb(1000), beside(false, finished), 1000, models.CostReal},
		{"finished deposit still active, no original", cdb(1000), beside(true, finished), 1000, models.CostReal},
		{"withdrawn", cdb(1000), beside(false, withdrawn), 1000, models.CostReal},
		{"withdrawn, no original", cdb(1000), beside(true, withdrawn), 1000, models.CostReal},
		{"other status", cdb(1000), beside(false, pending), 1000, models.CostReal},
		{"other status, no original", cdb(1000), beside(true, pending), 1000, models.CostReal},
		{"lot of another position", cdb(1000), beside(true, func(l *connectorCostLot) { l.ticker = "LCI" }), 1000, models.CostReal},
		{"only lots that do not count", cdb(1000), with(unconfigured), 0, models.CostNoDeposit},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := connectorCostService(t)
			connectorInsertPosition(t, svc, c.position)
			connectorInsertLots(t, svc, c.lots)
			checkConnectorCost(t, svc, c.cost, c.reason)
		})
	}
}

func TestConnectorCostWithOutdatedLots(t *testing.T) {
	cases := []struct {
		name     string
		position connectorCostPosition
		syncedAt string
		cost     float64
		reason   models.CostReason
	}{
		{"fixed income", connectorCostPosition{"CDB", "fixed_income", "pluggy", 1, 1000, false}, connectorOlderSync, 0, models.CostDepositsOutdated},
		{"Tesouro", connectorCostPosition{"CDB", "government_bond", "pluggy", 1, 1000, false}, "2041-03-15T09:59:59Z", 0, models.CostDepositsOutdated},
		{"written as the sync started", connectorCostPosition{"CDB", "fixed_income", "pluggy", 1, 1000, false}, "2041-03-15T10:00:00Z", 1000, models.CostReal},
		{"typed average", connectorCostPosition{"CDB", "fixed_income", "pluggy", 1, 1000, true}, connectorOlderSync, 1000, models.CostReal},
		{"IBKR", connectorCostPosition{"CDB", "international_bond", "ibkr", 1, 1000, false}, connectorOlderSync, 1000, models.CostReal},
		{"stock keeps its own reason", connectorCostPosition{"CDB", "stock", "pluggy", 1, 1000, false}, connectorOlderSync, 0, models.CostNotReported},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := connectorCostService(t)
			connectorInsertPosition(t, svc, c.position)
			connectorInsertLots(t, svc, []connectorCostLot{connectorEdit(connectorDeposit(1000), func(l *connectorCostLot) { l.syncedAt = c.syncedAt })})
			checkConnectorCost(t, svc, c.cost, c.reason)
		})
	}
}

func TestConnectorCostAfterTypedAverageIsCleared(t *testing.T) {
	cases := []struct {
		name   string
		clear  bool
		cost   float64
		reason models.CostReason
	}{
		{"typed", false, 1200, models.CostReal},
		{"typed then cleared", true, 0, models.CostDepositsDoNotAddUp},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := connectorCostService(t)
			connectorInsertPosition(t, svc, connectorCostPosition{"CDB", "fixed_income", "pluggy", 1, 1000, false})
			connectorInsertLots(t, svc, []connectorCostLot{connectorDeposit(1000)})
			typed := 1200.0
			if err := svc.SetManualAvgPrice(context.Background(), "CDB", &typed); err != nil {
				t.Fatal(err)
			}
			if c.clear {
				if err := svc.SetManualAvgPrice(context.Background(), "CDB", nil); err != nil {
					t.Fatal(err)
				}
			}
			checkConnectorCost(t, svc, c.cost, c.reason)
		})
	}
}

func FuzzConnectorDepositsReason(f *testing.F) {
	f.Add(1.0, 1000.0, 600.0, 400.0)
	f.Add(1.0, 1500.0, 1000.0, 0.0)
	f.Add(0.77, 8999.99999976, 4000.0, 5000.0)
	f.Fuzz(func(t *testing.T, quantity, cost, first, second float64) {
		if depositsReason(quantity, cost, []float64{first, second}) != models.CostReal {
			return
		}
		if first <= 0 || second <= 0 || math.Abs(cost-(first+second)) > 0.01+quantity*0.000001 {
			t.Errorf("real cost %v from deposits %v and %v, quantity %v", cost, first, second, quantity)
		}
	})
}

// Restoring gives every dollar position the broker's source, with the average from its snapshot.
func TestConnectorCostAfterRestore(t *testing.T) {
	cases := []struct {
		name, assetType, source string
		cost                    float64
		reason                  models.CostReason
	}{
		{"stock the broker never sent", "stock", connectorPluggySource, 0, models.CostNotReported},
		{"broker position", "international_stock", connectorIBKRSource, 300, models.CostReal},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
			ctx := context.Background()
			held := []models.HoldingPayload{{Ticker: "ACME", Quantity: 10, AveragePrice: 30, AssetType: c.assetType, Currency: "USD"}}
			if err := svc.upsertHoldings(ctx, held, c.source); err != nil {
				t.Fatal(err)
			}
			if err := svc.SnapshotPortfolio(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.removePositionsByTickers(ctx, c.source, []string{"ACME"}); err != nil {
				t.Fatal(err)
			}
			// Never unlocked: the background snapshot after a restore must not run against a closing database.
			svc.snapshotMu.Lock()
			if err := svc.RestorePosition(ctx, "ACME"); err != nil {
				t.Fatal(err)
			}
			checkConnectorCost(t, svc, c.cost, c.reason)
		})
	}
}
