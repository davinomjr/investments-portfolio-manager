package services

import (
	"context"
	"sort"

	"investments-portfolio-manager/backend/internal/models"
)

// cashflowOverrideCategories lists the seeded categories an override may pick, sorted by name,
// split by kind. The lists are never nil.
func (s *Service) cashflowOverrideCategories(ctx context.Context) (models.CashflowOverrideCategories, error) {
	spending, income, err := s.loadCashflowCategoryKinds(ctx)
	if err != nil {
		return models.CashflowOverrideCategories{}, err
	}
	return models.CashflowOverrideCategories{
		Spending: sortedCategoryNames(spending),
		Income:   sortedCategoryNames(income),
	}, nil
}

// sortedCategoryNames returns the names in sorted order without the Uncategorized fallback,
// which is never a choice.
func sortedCategoryNames(set map[string]bool) []string {
	names := make([]string, 0, len(set))
	for name := range set {
		if name != categoryUncategorized {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
