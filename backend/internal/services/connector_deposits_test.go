package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

func connectorReadDeposits(t *testing.T, svc *Service) models.DepositList {
	t.Helper()
	got, err := svc.DepositList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestConnectorDepositsMayBeMissing(t *testing.T) {
	position := func(ticker, assetType string, avg float64, typed bool) connectorCostPosition {
		return connectorCostPosition{ticker: ticker, assetType: assetType, source: "pluggy", quantity: 1, avg: avg, manual: typed}
	}
	lot := func(original *float64) connectorCostLot {
		return connectorCostLot{"CDB", "item-a", "ACTIVE", original, connectorNum(100), connectorNum(110), connectorLatestSync}
	}
	fixed := position("CDB", "fixed_income", 100, false)
	// With no original amount the import takes the balance, or the amount when the balance is not above zero.
	noOriginal := func(amount, balance float64) connectorCostLot {
		return connectorCostLot{"CDB", "item-a", "ACTIVE", nil, connectorNum(amount), connectorNum(balance), connectorLatestSync}
	}
	tests := []struct {
		name      string
		positions []connectorCostPosition
		lots      []connectorCostLot
		want      bool
	}{
		{"healthy", []connectorCostPosition{fixed}, []connectorCostLot{lot(connectorNum(100))}, false},
		{"no counted lot", []connectorCostPosition{fixed, position("LCI", "fixed_income", 100, false)},
			[]connectorCostLot{lot(connectorNum(100))}, true},
		{"tesouro with no lot", []connectorCostPosition{fixed, position("TD", "government_bond", 100, false)},
			[]connectorCostLot{lot(connectorNum(100))}, true},
		{"mixed position", []connectorCostPosition{position("CDB", "fixed_income", 150, false)},
			[]connectorCostLot{lot(connectorNum(100))}, true},
		{"typed average with its lots", []connectorCostPosition{position("CDB", "fixed_income", 150, true)},
			[]connectorCostLot{lot(connectorNum(100))}, false},
		{"typed average with no lot", []connectorCostPosition{fixed, position("LCI", "fixed_income", 100, true)},
			[]connectorCostLot{lot(connectorNum(100))}, true},
		{"a lot with no original amount", []connectorCostPosition{fixed}, []connectorCostLot{noOriginal(90, 100)}, false},
		{"no original amount and no balance", []connectorCostPosition{fixed}, []connectorCostLot{noOriginal(100, 0)}, false},
		{"known and unknown that add up", []connectorCostPosition{position("CDB", "fixed_income", 200, false)},
			[]connectorCostLot{lot(connectorNum(100)), noOriginal(90, 100)}, false},
		{"only an unknown amount, one missing", []connectorCostPosition{position("CDB", "fixed_income", 150, false)},
			[]connectorCostLot{noOriginal(100, 100)}, true},
		{"known and unknown, one missing", []connectorCostPosition{position("CDB", "fixed_income", 9200, false)},
			[]connectorCostLot{lot(connectorNum(100)), noOriginal(100, 100)}, true},
		{"tesouro with no original amount is not added up", []connectorCostPosition{position("CDB", "government_bond", 150, false)},
			[]connectorCostLot{noOriginal(100, 100)}, false},
		{"a stock needs no lot", []connectorCostPosition{position("FAKE3", "stock", 10, false)}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := connectorCostService(t)
			for _, p := range tt.positions {
				connectorInsertPosition(t, svc, p)
			}
			connectorInsertLots(t, svc, tt.lots)
			got := connectorReadDeposits(t, svc)
			if got.Syncs.LotsMayBeOutdated || got.SomeMayBeMissing != tt.want {
				t.Errorf("outdated %v, missing %v, want missing %v", got.Syncs.LotsMayBeOutdated, got.SomeMayBeMissing, tt.want)
			}
		})
	}
}

// While the lots may be out of date only that is reported, and not at all with nothing to be outdated.
func TestConnectorDepositsOutdated(t *testing.T) {
	tests := []struct {
		name, assetType string
		outdated        bool
	}{
		{"fixed income with no lot", "fixed_income", true},
		{"only a stock", "stock", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := connectorCostService(t)
			connectorInsertPosition(t, svc, connectorCostPosition{ticker: "A", assetType: tt.assetType, source: "pluggy", quantity: 1, avg: 1})
			got := connectorReadDeposits(t, svc)
			if got.Syncs.LotsMayBeOutdated != tt.outdated || got.SomeMayBeMissing {
				t.Errorf("outdated %v, missing %v, want outdated %v", got.Syncs.LotsMayBeOutdated, got.SomeMayBeMissing, tt.outdated)
			}
		})
	}
}

func TestConnectorLotsSourceTextIsMasked(t *testing.T) {
	lot := connectorOneLot(t, func(l *connectorStoredLot) {
		l.name, l.issuer, l.rateType = "CDB 12345-6", "bank@example.com", "CDI\n123456"
	})
	if lot.Product != "CDB [hidden]" || lot.Issuer != "[hidden]" || lot.Index != "CDI [hidden]" {
		t.Errorf("got %q, %q, %q", lot.Product, lot.Issuer, lot.Index)
	}
}
