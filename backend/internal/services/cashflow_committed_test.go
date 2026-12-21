package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowCommittedToday = "2026-12-21"
	cashflowCommittedAcc   = "fake-committed-acc"
	cashflowCommittedCat   = "fake-committed-cat"
)

func cashflowCommittedInt(v int) *int { return &v }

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

// committedClassify runs the real classifier, so the bucket comes from the status and date.
func committedClassify(row cashflowRow, override *cashflowOverride) cashflowClassified {
	in := cashflowInput{Row: row, AccountType: accountTypeBank, Override: override, Today: cashflowCommittedToday}
	return cashflowClassified{Input: in, Result: classifyCashflow(in)}
}

func committedData() cashflowData {
	return cashflowData{Today: cashflowCommittedToday}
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
	if len(list.Months) != 1 || list.Months[0].Month != "2027-01" || list.Months[0].Rows[0].Date != "2027-01-25" {
		t.Errorf("Months = %+v, want one 2027-01 group dated 2027-01-25", list.Months)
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

func TestCashflowCommittedEmptyList(t *testing.T) {
	realized := []cashflowClassified{committedClassify(committedRow("cm-paid", cashflowCommittedToday, -9), nil)}
	for name, rows := range map[string][]cashflowClassified{"nil": nil, "only realized": realized} {
		list := committedData().committedList(rows)
		if list.DueNow != nil || len(list.Months) != 0 || list.TotalCents != 0 {
			t.Errorf("%s: list = %+v, want empty", name, list)
		}
	}
}

func TestLoadCashflowReadsInstallments(t *testing.T) {
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", nil, nil)
	for _, id := range []string{"fake-cm-plan", "fake-cm-plain"} {
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: id, AccountID: cashflowLoadBankID, Date: "2027-01-10",
			Description: testfixture.Description("installment"), Amount: -30, Type: "DEBIT", Status: "PENDING",
		}, "")
	}
	if _, err := svc.DB.ExecContext(context.Background(),
		`UPDATE transactions SET installment_number = 2, total_installments = 4 WHERE id = 'fake-cm-plan'`); err != nil {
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
