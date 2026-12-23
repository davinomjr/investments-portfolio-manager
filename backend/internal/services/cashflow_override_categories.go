package services

import (
	"context"

	"investments-portfolio-manager/backend/internal/models"
)

// cashflowOverrideCategoriesSQL lists the seed by name, so the summary lists come out sorted.
const cashflowOverrideCategoriesSQL = `SELECT name, kind FROM cashflow_categories ORDER BY name`

// cashflowOverrideCategories reads the seeded categories an override may pick, split by kind.
func (s *Service) cashflowOverrideCategories(ctx context.Context) (models.CashflowOverrideCategories, error) {
	out := models.CashflowOverrideCategories{Spending: []string{}, Income: []string{}}
	rows, err := s.DB.QueryContext(ctx, cashflowOverrideCategoriesSQL)
	if err != nil {
		return models.CashflowOverrideCategories{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			return models.CashflowOverrideCategories{}, err
		}
		if name == categoryUncategorized {
			continue
		}
		switch kind {
		case kindSpending:
			out.Spending = append(out.Spending, name)
		case kindIncome:
			out.Income = append(out.Income, name)
		}
	}
	if err := rows.Err(); err != nil {
		return models.CashflowOverrideCategories{}, err
	}
	return out, nil
}
