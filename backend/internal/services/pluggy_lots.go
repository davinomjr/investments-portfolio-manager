package services

import (
	"context"
	"log"
	"strings"
	"time"
)

// upsertPluggyLots writes one fixed_income_lots row per raw Pluggy investment
// whose asset type is fixed_income or government_bond, whatever its status
// (ACTIVE, TOTAL_WITHDRAWAL, …). Lots are never deleted: a lot missing from a
// later response keeps its stored row, and a lot that goes ACTIVE ->
// TOTAL_WITHDRAWAL gets its status (and every other column) updated in place.
// A missing balance is stored as 0 (the model uses a plain float64), never
// NULL. position_ticker can be ” or point to a merged ticker with no stored
// position (withdrawn lots, tickerless rows), so readers must join leniently.
func (s *Service) upsertPluggyLots(ctx context.Context, investments []PluggyInvestment) error {
	lots := make([]PluggyInvestment, 0, len(investments))
	noID := 0
	for _, inv := range investments {
		assetType := pluggyAssetType(inv.Type, inv.Subtype)
		if assetType != "fixed_income" && assetType != "government_bond" {
			continue
		}
		// Lots are never deleted, so an id-less one would sit under key ''
		// forever and be shared by every id-less investment.
		if strings.TrimSpace(inv.ID) == "" {
			noID++
			continue
		}
		lots = append(lots, inv)
	}
	if noID > 0 {
		log.Printf("pluggy lots: skipped %d without id", noID)
	}
	if len(lots) == 0 {
		return nil
	}
	syncedAt := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, inv := range lots {
		assetType := pluggyAssetType(inv.Type, inv.Subtype)
		positionTicker, _ := pluggyTickerAndName(inv, assetType)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO fixed_income_lots(
				id, item_id, position_ticker, name, subtype, issuer,
				issue_date, due_date, grace_period_date,
				amount_original, amount, balance, taxes, taxes2, rate,
				rate_type, fixed_annual_rate, status, updated_at, synced_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				item_id = excluded.item_id,
				position_ticker = excluded.position_ticker,
				name = excluded.name,
				subtype = excluded.subtype,
				issuer = excluded.issuer,
				issue_date = excluded.issue_date,
				due_date = excluded.due_date,
				grace_period_date = excluded.grace_period_date,
				amount_original = excluded.amount_original,
				amount = excluded.amount,
				balance = excluded.balance,
				taxes = excluded.taxes,
				taxes2 = excluded.taxes2,
				rate = excluded.rate,
				rate_type = excluded.rate_type,
				fixed_annual_rate = excluded.fixed_annual_rate,
				status = excluded.status,
				updated_at = excluded.updated_at,
				synced_at = excluded.synced_at`,
			inv.ID,
			inv.ItemID,
			positionTicker,
			inv.Name,
			inv.Subtype,
			inv.Issuer,
			inv.IssueDate,
			inv.DueDate,
			inv.GracePeriodDate,
			nullableFloat(inv.AmountOriginal),
			nullableFloat(inv.Amount),
			inv.Balance,
			nullableFloat(inv.Taxes),
			nullableFloat(inv.Taxes2),
			nullableFloat(inv.Rate),
			inv.RateType,
			nullableFloat(inv.FixedAnnualRate),
			inv.Status,
			nullIfEmpty(inv.UpdatedAt),
			syncedAt,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// nullableFloat binds NULL for an absent Pluggy number and the value itself
// (including a real 0) when Pluggy sent one.
func nullableFloat(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}
