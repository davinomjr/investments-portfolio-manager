package services

import (
	"context"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/redact"
)

// reviewAverage names the latest full month and averages the up-to-six full months before
// it, leaving it out so an unusual month cannot raise its own average. With no earlier
// full month the average is null and nothing is listed; with no full month it is nil.
func (d cashflowData) reviewAverage(summaries map[string]cashflowMonthSummary) *models.ReviewAverage {
	full := d.fullMonths()
	if len(full) == 0 {
		return nil
	}
	reviewed := full[len(full)-1]
	out := &models.ReviewAverage{
		ReviewedMonth:   reviewed,
		IsPreviousMonth: reviewed == cashflowAddMonths(cashflowMonthOf(d.Today), -1),
		MonthsAveraged:  []string{},
		CategoriesCents: map[string]int64{},
	}
	if len(full) == 1 {
		return out
	}
	prior := full[:len(full)-1]
	months := prior[len(prior)-min(len(prior), cashflowAverageMonths):]
	avg := spendingAveragesOver(months, summaries)
	cats := make(map[string]int64, len(avg.CategoryCents))
	for c, v := range avg.CategoryCents {
		cats[c] = v
	}
	// A category only in the reviewed month is listed with zero, so the list covers both sides.
	for c := range summaries[reviewed].SpendingByCategory {
		if _, ok := cats[c]; !ok {
			cats[c] = 0
		}
	}
	out.MonthsAveraged = months
	out.TotalCents = avg.SpendingCents
	out.CategoriesCents = cats
	return out
}

// cashflowAccountLabels masks account names the same way as other connector output.
func cashflowAccountLabels(d cashflowData) []models.AccountLabel {
	items := make([]redact.Named, 0, len(d.Accounts))
	for _, a := range d.Accounts {
		items = append(items, redact.Named{ID: a.ID, Name: a.Name})
	}
	labels := redact.Labels(items)
	out := make([]models.AccountLabel, 0, len(items))
	for _, it := range items {
		out = append(out, models.AccountLabel{ID: it.ID, Label: labels[it.ID]})
	}
	return out
}

// Cashflow returns the page summary with the review average and account labels.
func (s *Service) Cashflow(ctx context.Context) (models.Cashflow, error) {
	d, raw, err := s.cashflowSnapshot(ctx)
	if err != nil {
		return models.Cashflow{}, err
	}
	summary, err := s.summaryFrom(ctx, d, raw)
	if err != nil {
		return models.Cashflow{}, err
	}
	rows := d.classifyAll()
	summaries := cashflowMonthSummaries(rows)
	review := d.reviewAverage(summaries)
	out := models.Cashflow{
		Summary:       summary,
		ReviewAverage: review,
		AccountLabels: cashflowAccountLabels(d),
	}
	out.ProvisionalOverview, out.ProvisionalSpending, out.ProvisionalCommitments = d.connectorProvisional(rows, review)
	return out, nil
}
