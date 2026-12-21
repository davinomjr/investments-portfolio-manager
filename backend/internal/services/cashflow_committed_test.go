package services

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowCommittedToday      = "2026-12-21"
	cashflowCommittedAcc        = "fake-committed-acc"
	cashflowCommittedCat        = "fake-committed-cat"
	cashflowCommittedSeed       = 7
	cashflowCommittedGenRows    = 200
	cashflowCommittedInstallSQL = `UPDATE transactions SET installment_number = 2, total_installments = 4 WHERE id = ?`
)

func cashflowCommittedInt(v int) *int { return &v }

func cashflowCommittedString(v string) *string { return &v }

// committedRow is a future-dated PENDING bank debit, the shape the committed bucket is for.
func committedRow(id, date string, amount float64) cashflowRow {
	return cashflowRow{
		ID:               id,
		AccountID:        cashflowCommittedAcc,
		Date:             date,
		Description:      testfixture.Description("committed row"),
		Type:             txTypeDebit,
		Status:           txStatusPending,
		Amount:           amount,
		PluggyCategoryID: cashflowCommittedCat,
	}
}

// committedClassifyAs runs the real classifier, so the bucket comes from the status and date.
func committedClassifyAs(accountType string, row cashflowRow, override *cashflowOverride) cashflowClassified {
	in := cashflowInput{Row: row, AccountType: accountType, Override: override, Today: cashflowCommittedToday}
	return cashflowClassified{Input: in, Result: classifyCashflow(in)}
}

func committedClassify(row cashflowRow, override *cashflowOverride) cashflowClassified {
	return committedClassifyAs(accountTypeBank, row, override)
}

func committedData() cashflowData {
	return cashflowData{Today: cashflowCommittedToday}
}

// committedRowsOf lists every row in the due-now group and the later months.
func committedRowsOf(list cashflowCommittedList) []cashflowCommittedRow {
	var out []cashflowCommittedRow
	if list.DueNow != nil {
		out = append(out, list.DueNow.Rows...)
	}
	for _, m := range list.Months {
		out = append(out, m.Rows...)
	}
	return out
}

func TestCashflowCommittedFuturePendingStaysOutOfRealized(t *testing.T) {
	rows := []cashflowClassified{
		committedClassify(committedRow("cm-future", "2027-01-10", -50), nil),
		committedClassify(committedRow("cm-today", cashflowCommittedToday, -30), nil),
	}
	if rows[0].Result.Bucket != bucketCommitted {
		t.Fatalf("future pending bucket = %q, want committed", rows[0].Result.Bucket)
	}
	if rows[1].Result.Bucket == bucketCommitted {
		t.Fatalf("pending row dated today is committed, want realized")
	}

	summaries := cashflowMonthSummaries(rows)
	if s := summaries["2027-01"]; s.SpendingCents != 0 || s.IncomeCents != 0 {
		t.Errorf("future month realized spending = %d, want 0", s.SpendingCents)
	}
	if s := summaries["2026-12"]; s.SpendingCents != 3000 {
		t.Errorf("today's pending row realized spending = %d, want 3000", s.SpendingCents)
	}

	list := committedData().committedList(rows)
	if list.DueNow != nil {
		t.Errorf("DueNow = %+v, want nil: the today row is realized", list.DueNow)
	}
	if len(list.Months) != 1 || list.Months[0].Month != "2027-01" || list.Months[0].Cents != 5000 {
		t.Errorf("Months = %+v, want one 2027-01 group of 5000", list.Months)
	}
	if list.TotalCents != 5000 {
		t.Errorf("TotalCents = %d, want 5000", list.TotalCents)
	}
}

func TestCashflowCommittedGroupsByEffectiveMonth(t *testing.T) {
	late := committedRow("cm-late", "2027-02-15", -100)
	late.InstallmentNumber = cashflowCommittedInt(2)
	late.TotalInstallments = cashflowCommittedInt(3)
	rows := []cashflowClassified{
		committedClassify(late, nil),
		committedClassify(committedRow("cm-b", "2027-01-03", -1), nil),
		committedClassify(committedRow("cm-a", "2027-01-03", -5.25), nil),
		committedClassify(committedRow("cm-c", "2027-01-10", -20.50), nil),
	}

	list := committedData().committedList(rows)
	if list.DueNow != nil {
		t.Fatalf("DueNow = %+v, want nil", list.DueNow)
	}
	if len(list.Months) != 2 || list.Months[0].Month != "2027-01" || list.Months[1].Month != "2027-02" {
		t.Fatalf("Months = %+v, want 2027-01 then 2027-02", list.Months)
	}

	jan := list.Months[0]
	if jan.Cents != 2675 || jan.Count != 3 {
		t.Errorf("2027-01 Cents/Count = %d/%d, want 2675/3", jan.Cents, jan.Count)
	}
	wantIDs := []string{"cm-a", "cm-b", "cm-c"}
	for i, id := range wantIDs {
		if jan.Rows[i].ID != id {
			t.Errorf("2027-01 row %d = %s, want %s (date then id)", i, jan.Rows[i].ID, id)
		}
	}
	if jan.Rows[0].Cents != 525 || jan.Rows[2].Cents != 2050 {
		t.Errorf("2027-01 row magnitudes = %d, %d; want 525 and 2050", jan.Rows[0].Cents, jan.Rows[2].Cents)
	}

	feb := list.Months[1]
	if feb.Cents != 10000 || feb.Count != 1 || len(feb.Rows) != 1 {
		t.Fatalf("2027-02 = %+v, want one row of 10000", feb)
	}
	got := feb.Rows[0]
	if got.ID != "cm-late" || got.AccountID != cashflowCommittedAcc || got.Date != "2027-02-15" || got.Category == "" || got.Cents != 10000 {
		t.Errorf("2027-02 row = %+v", got)
	}
	if got.InstallmentNumber == nil || *got.InstallmentNumber != 2 || got.TotalInstallments == nil || *got.TotalInstallments != 3 {
		t.Errorf("installments = %v/%v, want 2/3", got.InstallmentNumber, got.TotalInstallments)
	}
	if jan.Rows[0].InstallmentNumber != nil || jan.Rows[0].TotalInstallments != nil {
		t.Errorf("row without installments carries %v/%v, want nil/nil", jan.Rows[0].InstallmentNumber, jan.Rows[0].TotalInstallments)
	}

	if list.TotalCents != jan.Cents+feb.Cents || list.TotalCents != 12675 {
		t.Errorf("TotalCents = %d, want %d", list.TotalCents, jan.Cents+feb.Cents)
	}
}

func TestCashflowCommittedMovedIntoCurrentMonthIsDueNow(t *testing.T) {
	back := -1
	rows := []cashflowClassified{
		committedClassify(committedRow("cm-moved", "2027-01-05", -40), &cashflowOverride{MonthOffset: &back}),
	}
	if rows[0].Result.Bucket != bucketCommitted || rows[0].Result.EffectiveMonth != "2026-12" {
		t.Fatalf("moved row = bucket %q month %q, want committed 2026-12", rows[0].Result.Bucket, rows[0].Result.EffectiveMonth)
	}

	list := committedData().committedList(rows)
	if list.DueNow == nil || list.DueNow.Month != "2026-12" || list.DueNow.Cents != 4000 || list.DueNow.Count != 1 {
		t.Fatalf("DueNow = %+v, want 2026-12 with 4000", list.DueNow)
	}
	if got := list.DueNow.Rows[0]; got.Date != "2027-01-05" || got.EffectiveDate != "2026-12-05" {
		t.Errorf("moved row dates = own %q effective %q, want 2027-01-05 and 2026-12-05", got.Date, got.EffectiveDate)
	}
	if len(list.Months) != 0 {
		t.Errorf("Months = %+v, want none: the row belongs to the current month", list.Months)
	}
	if list.TotalCents != 4000 {
		t.Errorf("TotalCents = %d, want 4000", list.TotalCents)
	}
}

func TestCashflowCommittedMovedLaterGoesToThatMonth(t *testing.T) {
	forward := 1
	rows := []cashflowClassified{
		committedClassify(committedRow("cm-later", "2026-12-25", -40), &cashflowOverride{MonthOffset: &forward}),
	}
	list := committedData().committedList(rows)
	if list.DueNow != nil {
		t.Errorf("DueNow = %+v, want nil", list.DueNow)
	}
	if len(list.Months) != 1 || list.Months[0].Month != "2027-01" {
		t.Fatalf("Months = %+v, want one 2027-01 group", list.Months)
	}
	if got := list.Months[0].Rows[0]; got.Date != "2026-12-25" || got.EffectiveDate != "2027-01-25" {
		t.Errorf("moved row dates = own %q effective %q, want 2026-12-25 and 2027-01-25", got.Date, got.EffectiveDate)
	}
}

func TestCashflowCommittedEarlierEffectiveMonthIsDueNow(t *testing.T) {
	back := -1
	rows := []cashflowClassified{
		committedClassify(committedRow("cm-earlier", "2026-12-25", -10), &cashflowOverride{MonthOffset: &back}),
		committedClassify(committedRow("cm-this-month", "2026-12-28", -15), nil),
	}
	for _, r := range rows {
		if r.Result.Bucket != bucketCommitted {
			t.Fatalf("row %s bucket = %q, want committed", r.Input.Row.ID, r.Result.Bucket)
		}
	}

	list := committedData().committedList(rows)
	if list.DueNow == nil || list.DueNow.Month != "2026-12" || list.DueNow.Count != 2 || list.DueNow.Cents != 2500 {
		t.Fatalf("DueNow = %+v, want 2026-12 with 2 rows and 2500", list.DueNow)
	}
	if len(list.Months) != 0 {
		t.Errorf("Months = %+v, want none", list.Months)
	}
	if list.TotalCents != 2500 {
		t.Errorf("TotalCents = %d, want 2500", list.TotalCents)
	}
}

func TestCashflowCommittedRowCarriesOverrideKind(t *testing.T) {
	tests := []struct {
		name     string
		override *cashflowOverride
		want     string
	}{
		{name: "kind override", override: &cashflowOverride{Kind: cashflowCommittedString(kindSpending)}, want: kindSpending},
		{name: "override without kind", override: &cashflowOverride{Category: "Food"}, want: ""},
		{name: "no override", override: nil, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			list := committedData().committedList([]cashflowClassified{
				committedClassify(committedRow("cm-kind", "2027-01-10", -10), tt.override),
			})
			rows := committedRowsOf(list)
			if len(rows) != 1 {
				t.Fatalf("rows = %d, want 1", len(rows))
			}
			if rows[0].Kind != tt.want {
				t.Errorf("Kind = %q, want %q", rows[0].Kind, tt.want)
			}
		})
	}
}

func TestCashflowCommittedSkipsUnparseableEffectiveMonth(t *testing.T) {
	// "zzz" sorts after the BRT today, so the classifier commits it, but it has no month.
	bad := committedClassify(committedRow("cm-bad", "zzz", -10), nil)
	if bad.Result.Bucket != bucketCommitted || bad.Result.EffectiveMonth != "" {
		t.Fatalf("bad row = bucket %q month %q, want committed with no month", bad.Result.Bucket, bad.Result.EffectiveMonth)
	}
	good := committedClassify(committedRow("cm-good", "2027-01-10", -20), nil)

	list := committedData().committedList([]cashflowClassified{bad, good})
	if list.DueNow != nil {
		t.Errorf("DueNow = %+v, want nil: an unparseable row is not due now", list.DueNow)
	}
	if len(list.Months) != 1 || list.Months[0].Month != "2027-01" || list.Months[0].Count != 1 {
		t.Errorf("Months = %+v, want one 2027-01 group with only the good row", list.Months)
	}
	if list.TotalCents != 2000 {
		t.Errorf("TotalCents = %d, want 2000", list.TotalCents)
	}
}

func TestCashflowCommittedUnparseableTodayIsEmpty(t *testing.T) {
	rows := []cashflowClassified{{
		Input:  cashflowInput{Row: committedRow("cm-x", "2027-01-10", -1)},
		Result: cashflowResult{Bucket: bucketCommitted, EffectiveMonth: "2027-01", EffectiveDate: "2027-01-10", Cents: -100},
	}}
	list := cashflowData{Today: "not-a-date"}.committedList(rows)
	if list.DueNow != nil || len(list.Months) != 0 || list.TotalCents != 0 {
		t.Errorf("list = %+v, want empty when today does not parse", list)
	}
}

// Card purchases are stored as positive DEBIT amounts and card credits as negative ones;
// the card sign flip turns both into the owner's cash effect before the magnitude is taken.
func TestCashflowCommittedNetMatchesSignedSum(t *testing.T) {
	purchase := committedRow("cm-card-buy", "2027-02-03", 80)
	refund := committedRow("cm-card-refund", "2027-02-04", -20)
	refund.Type = txTypeCredit
	bankCredit := committedRow("cm-bank-in", "2027-02-05", 50)
	bankCredit.Type = txTypeCredit

	rows := []cashflowClassified{
		committedClassifyAs(accountTypeCredit, purchase, nil),
		committedClassifyAs(accountTypeCredit, refund, nil),
		committedClassify(bankCredit, nil),
	}
	list := committedData().committedList(rows)
	if len(list.Months) != 1 || list.Months[0].Month != "2027-02" {
		t.Fatalf("Months = %+v, want one 2027-02 group", list.Months)
	}
	month := list.Months[0]
	// Outflows are positive, inflows negative: 8000 - 2000 - 5000.
	const wantNet int64 = 1000
	if month.Cents != wantNet || month.Count != 3 {
		t.Errorf("2027-02 Cents/Count = %d/%d, want %d/3", month.Cents, month.Count, wantNet)
	}
	wantRows := map[string]int64{"cm-card-buy": 8000, "cm-card-refund": -2000, "cm-bank-in": -5000}
	for _, r := range month.Rows {
		if r.Cents != wantRows[r.ID] {
			t.Errorf("row %s Cents = %d, want %d", r.ID, r.Cents, wantRows[r.ID])
		}
	}
	if list.TotalCents != wantNet {
		t.Errorf("TotalCents = %d, want %d", list.TotalCents, wantNet)
	}
}

func TestCashflowCommittedEmptyList(t *testing.T) {
	realized := []cashflowClassified{committedClassify(committedRow("cm-paid", cashflowCommittedToday, -9), nil)}
	for name, rows := range map[string][]cashflowClassified{"nil": nil, "only realized": realized} {
		list := committedData().committedList(rows)
		if list.DueNow != nil || len(list.Months) != 0 || list.TotalCents != 0 {
			t.Errorf("%s: list = %+v, want empty", name, list)
		}
	}
}

// Generated rows check the partition for every combination of status, account, type, date and offset.
func TestCashflowCommittedGeneratedPartition(t *testing.T) {
	rng := rand.New(rand.NewSource(cashflowCommittedSeed))
	base := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)

	var all []cashflowClassified
	future := map[string]bool{}
	for i := range cashflowCommittedGenRows {
		id := fmt.Sprintf("gen-%03d", i)
		row := cashflowRow{
			ID:          id,
			AccountID:   cashflowCommittedAcc,
			Date:        base.AddDate(0, rng.Intn(6), rng.Intn(28)).Format(cashflowDayLayout),
			Description: testfixture.Description("generated row"),
			Type:        []string{txTypeDebit, txTypeCredit}[rng.Intn(2)],
			Status:      []string{txStatusPending, txStatusPosted}[rng.Intn(2)],
			Amount:      float64(rng.Intn(20001)-10000) / 100,
		}
		accountType := []string{accountTypeBank, accountTypeCredit}[rng.Intn(2)]
		var override *cashflowOverride
		if rng.Intn(4) > 0 {
			m := []int{-1, 0, 1}[rng.Intn(3)]
			override = &cashflowOverride{MonthOffset: &m}
		}
		all = append(all, committedClassifyAs(accountType, row, override))
		if row.Status == txStatusPending && row.Date > cashflowCommittedToday {
			future[id] = true
		}
	}
	if len(future) == 0 {
		t.Fatal("generated no future pending rows; the check would be vacuous")
	}

	list := committedData().committedList(all)
	seen := map[string]int{}
	for _, r := range committedRowsOf(list) {
		seen[r.ID]++
	}
	for _, c := range all {
		id := c.Input.Row.ID
		committed := c.Result.Bucket == bucketCommitted
		if committed != future[id] {
			t.Errorf("row %s committed = %v, want %v", id, committed, future[id])
		}
		want := 0
		if future[id] {
			want = 1
		}
		if seen[id] != want {
			t.Errorf("row %s appears %d times in committed list, want %d", id, seen[id], want)
		}
	}

	var realized []cashflowClassified
	for _, c := range all {
		if !future[c.Input.Row.ID] {
			realized = append(realized, c)
		}
	}
	with := cashflowMonthSummaries(all)
	without := cashflowMonthSummaries(realized)
	for month, s := range with {
		if w, ok := without[month]; ok {
			if !reflect.DeepEqual(s, w) {
				t.Errorf("month %s summary changed by committed rows:\n got %+v\nwant %+v", month, s, w)
			}
			continue
		}
		zero := newCashflowMonthSummary(month)
		cashflowFinishSummary(&zero)
		if !reflect.DeepEqual(s, zero) {
			t.Errorf("month %s has summary from committed rows only: %+v", month, s)
		}
	}
}

func TestLoadCashflowReadsInstallments(t *testing.T) {
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, accountTypeBank, "", nil, nil)
	for _, id := range []string{"fake-cm-plan", "fake-cm-plain"} {
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: id, AccountID: cashflowLoadBankID, Date: "2027-01-10",
			Description: testfixture.Description("installment"), Amount: -30, Type: txTypeDebit, Status: txStatusPending,
		}, "")
	}
	if _, err := svc.DB.ExecContext(context.Background(), cashflowCommittedInstallSQL, "fake-cm-plan"); err != nil {
		t.Fatalf("set installments: %v", err)
	}

	data := cashflowLoadMust(t, svc)
	if len(data.Inputs) != 2 {
		t.Fatalf("len(Inputs) = %d, want 2", len(data.Inputs))
	}
	for _, in := range data.Inputs {
		switch in.Row.ID {
		case "fake-cm-plan":
			if in.Row.InstallmentNumber == nil || *in.Row.InstallmentNumber != 2 || in.Row.TotalInstallments == nil || *in.Row.TotalInstallments != 4 {
				t.Errorf("plan installments = %v/%v, want 2/4", in.Row.InstallmentNumber, in.Row.TotalInstallments)
			}
		case "fake-cm-plain":
			if in.Row.InstallmentNumber != nil || in.Row.TotalInstallments != nil {
				t.Errorf("NULL installments loaded as %v/%v, want nil/nil", in.Row.InstallmentNumber, in.Row.TotalInstallments)
			}
		}
	}
}
