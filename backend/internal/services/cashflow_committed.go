package services

import (
	"cmp"
	"maps"
	"slices"
)

// cashflowCommittedRow is one future-dated pending row. Cents is the spending magnitude,
// so an outflow is positive.
type cashflowCommittedRow struct {
	ID, AccountID, Date, Category, Sub   string
	Cents                                int64
	InstallmentNumber, TotalInstallments *int
}

type cashflowCommittedMonth struct {
	Month string
	Cents int64
	Count int
	Rows  []cashflowCommittedRow
}

type cashflowCommittedList struct {
	DueNow     *cashflowCommittedMonth
	Months     []cashflowCommittedMonth
	TotalCents int64
}

// committedList groups the committed rows by effective month. Rows whose month is the
// current one or earlier share the DueNow group, because they stay committed until their
// date passes.
func (d cashflowData) committedList(rows []cashflowClassified) cashflowCommittedList {
	current := cashflowMonthOf(d.Today)
	groups := map[string]*cashflowCommittedMonth{}
	for _, r := range rows {
		if r.Result.Bucket != bucketCommitted {
			continue
		}
		month := r.Result.EffectiveMonth
		if month <= current {
			month = current
		}
		g, ok := groups[month]
		if !ok {
			g = &cashflowCommittedMonth{Month: month}
			groups[month] = g
		}
		g.Rows = append(g.Rows, cashflowCommittedRowOf(r))
		g.Cents += -r.Result.Cents
		g.Count++
	}

	var out cashflowCommittedList
	if g, ok := groups[current]; ok {
		delete(groups, current)
		sortCommittedRows(g.Rows)
		out.DueNow = g
		out.TotalCents += g.Cents
	}
	for _, month := range slices.Sorted(maps.Keys(groups)) {
		g := groups[month]
		sortCommittedRows(g.Rows)
		out.Months = append(out.Months, *g)
		out.TotalCents += g.Cents
	}
	return out
}

func cashflowCommittedRowOf(r cashflowClassified) cashflowCommittedRow {
	return cashflowCommittedRow{
		ID:                r.Input.Row.ID,
		AccountID:         r.Input.Row.AccountID,
		Date:              r.Result.EffectiveDate,
		Category:          r.Result.Category,
		Sub:               r.Result.Sub,
		Cents:             -r.Result.Cents,
		InstallmentNumber: r.Input.Row.InstallmentNumber,
		TotalInstallments: r.Input.Row.TotalInstallments,
	}
}

func sortCommittedRows(rows []cashflowCommittedRow) {
	slices.SortFunc(rows, func(a, b cashflowCommittedRow) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.ID, b.ID))
	})
}
