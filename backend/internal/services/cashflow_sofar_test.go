package services

import (
	"testing"
)

const (
	cashflowSoFarToday    = "2026-12-21"
	cashflowSoFarFirstAll = "2026-09-01"
)

func cashflowSoFarData(today, firstDate string) cashflowData {
	a := cashflowMonthsAcct("a", firstDate, "2026-01-01T00:00:00Z")
	return cashflowData{Today: today, Accounts: []cashflowAccount{a}}
}

func cashflowSoFarRow(date string, offset int, bucket cashflowBucket, sub, category string, cents int64) cashflowClassified {
	month, eff := cashflowEffectiveDate(date, offset)
	return cashflowClassified{Result: cashflowResult{
		Bucket: bucket, Sub: sub, Category: category,
		EffectiveMonth: month, EffectiveDate: eff, Cents: cents,
	}}
}

// cashflowSoFarSpend takes the spending amount as a positive magnitude. Outflows are
// stored negative, so a negative argument is a refund.
func cashflowSoFarSpend(date string, amount int64) cashflowClassified {
	return cashflowSoFarRow(date, 0, bucketSpending, "", "Food", -amount)
}

func cashflowSoFarIncome(date string, cents int64) cashflowClassified {
	return cashflowSoFarRow(date, 0, bucketIncome, "", "Salary", cents)
}

func TestCashflowSoFarCutoffInCurrentMonth(t *testing.T) {
	data := cashflowSoFarData(cashflowSoFarToday, "2026-12-01")
	rows := []cashflowClassified{
		cashflowSoFarIncome("2026-12-21", 500),
		cashflowSoFarIncome("2026-12-22", 900),
		cashflowSoFarSpend("2026-12-01", 100),
		cashflowSoFarSpend("2026-12-21", 50),
		cashflowSoFarSpend("2026-12-22", 7000),
	}
	got := data.thisMonthSoFar(rows)
	if got.Day != 21 || got.Month != "2026-12" {
		t.Fatalf("day, month = %d, %q; want 21, 2026-12", got.Day, got.Month)
	}
	if got.Income.Current != 500 {
		t.Errorf("income current = %d, want 500", got.Income.Current)
	}
	if got.Spending.Current != 150 {
		t.Errorf("spending current = %d, want 150", got.Spending.Current)
	}
}

func TestCashflowSoFarUsualCutoff(t *testing.T) {
	data := cashflowSoFarData(cashflowSoFarToday, cashflowSoFarFirstAll)
	rows := []cashflowClassified{
		cashflowSoFarSpend("2026-09-21", 300),
		cashflowSoFarSpend("2026-09-22", 9000),
		cashflowSoFarSpend("2026-10-05", 600),
		cashflowSoFarSpend("2026-11-21", 900),
		cashflowSoFarSpend("2026-11-30", 5000),
		cashflowSoFarIncome("2026-09-21", 1000),
		cashflowSoFarIncome("2026-09-22", 4000),
	}
	got := data.thisMonthSoFar(rows)
	if got.MonthsUsed != 3 {
		t.Fatalf("MonthsUsed = %d, want 3", got.MonthsUsed)
	}
	if got.Spending.Usual == nil || *got.Spending.Usual != 600 {
		t.Errorf("spending usual = %v, want 600", got.Spending.Usual)
	}
	if got.Spending.Delta.Flag != cashflowFlagGood {
		t.Errorf("spending flag = %q, want good (below usual)", got.Spending.Delta.Flag)
	}
	if got.Income.Usual == nil || *got.Income.Usual != 333 {
		t.Errorf("income usual = %v, want 333", got.Income.Usual)
	}
}

func TestCashflowSoFarMonthsUsed(t *testing.T) {
	tests := []struct {
		name      string
		firstDate string
		want      int
	}{
		{"no full months", "2026-12-01", 0},
		{"one full month", "2026-11-01", 1},
		{"two full months", "2026-10-01", 2},
		{"three full months", "2026-09-01", 3},
	}
	rows := []cashflowClassified{
		cashflowSoFarSpend("2026-09-10", 300),
		cashflowSoFarSpend("2026-10-10", 300),
		cashflowSoFarSpend("2026-11-10", 300),
		cashflowSoFarSpend("2026-12-01", 90000),
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowSoFarData(cashflowSoFarToday, tt.firstDate).thisMonthSoFar(rows)
			if got.MonthsUsed != tt.want {
				t.Fatalf("MonthsUsed = %d, want %d", got.MonthsUsed, tt.want)
			}
			if tt.want == 0 {
				if got.Spending.Usual != nil || got.Income.Usual != nil ||
					got.Surplus.Usual != nil || got.InvestedNet.Usual != nil {
					t.Errorf("usual should be nil with no months")
				}
				if got.Categories["Food"].Usual != nil {
					t.Errorf("category usual should be nil with no months")
				}
				return
			}
			if got.Spending.Usual == nil || *got.Spending.Usual != 300 {
				t.Errorf("spending usual = %v, want 300 (current month must not leak in)", got.Spending.Usual)
			}
		})
	}
}

func TestCashflowSoFarMovedRowClamp(t *testing.T) {
	// A row dated 2026-08-31 moved three months lands on 2026-11-30.
	rows := []cashflowClassified{cashflowSoFarRow("2026-08-31", 3, bucketSpending, "", "Food", -300)}
	tests := []struct {
		name  string
		today string
		want  *int64
	}{
		{"cut-off 30 includes the clamped row", "2026-12-31", ptrInt64(100)},
		{"cut-off 29 excludes the clamped row", "2026-12-29", ptrInt64(0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowSoFarData(tt.today, cashflowSoFarFirstAll).thisMonthSoFar(rows)
			if got.Spending.Usual == nil || *got.Spending.Usual != *tt.want {
				t.Errorf("spending usual = %v, want %d", got.Spending.Usual, *tt.want)
			}
		})
	}
}

func TestCashflowSoFarCutoffClampedInShortMonths(t *testing.T) {
	// Today is the 31st, so the February reference uses cut-off 28.
	data := cashflowSoFarData("2026-03-31", "2025-12-01")
	rows := []cashflowClassified{
		cashflowSoFarSpend("2025-12-31", 100),
		cashflowSoFarSpend("2026-01-31", 200),
		cashflowSoFarSpend("2026-02-28", 300),
		cashflowSoFarSpend("2026-03-31", 9999),
	}
	got := data.thisMonthSoFar(rows)
	if got.MonthsUsed != 3 {
		t.Fatalf("MonthsUsed = %d, want 3", got.MonthsUsed)
	}
	if got.Spending.Usual == nil || *got.Spending.Usual != 200 {
		t.Errorf("spending usual = %v, want 200", got.Spending.Usual)
	}
	if got.Spending.Current != 9999 {
		t.Errorf("spending current = %d, want 9999", got.Spending.Current)
	}
}

func TestCashflowSoFarCategories(t *testing.T) {
	data := cashflowSoFarData(cashflowSoFarToday, cashflowSoFarFirstAll)
	rows := []cashflowClassified{
		cashflowSoFarSpend("2026-09-10", 300),
		cashflowSoFarSpend("2026-10-10", 300),
		cashflowSoFarSpend("2026-11-10", 300),
		cashflowSoFarRow("2026-09-05", 0, bucketSpending, "", "Rent", -1000),
		cashflowSoFarSpend("2026-12-02", 400),
	}
	got := data.thisMonthSoFar(rows)
	food := got.Categories["Food"]
	if food.Current != 400 || food.Usual == nil || *food.Usual != 300 || food.Delta.Flag != cashflowFlagBad {
		t.Errorf("Food = %+v, want current 400, usual 300, bad", food)
	}
	rent := got.Categories["Rent"]
	if rent.Current != 0 || rent.Usual == nil || *rent.Usual != 333 || rent.Delta.Flag != cashflowFlagGood {
		t.Errorf("Rent = %+v, want current 0, usual 333, good", rent)
	}
}

func TestCashflowSoFarBaseZeroIsNew(t *testing.T) {
	data := cashflowSoFarData(cashflowSoFarToday, cashflowSoFarFirstAll)
	got := data.thisMonthSoFar([]cashflowClassified{cashflowSoFarIncome("2026-12-01", 500)})
	if got.Income.Usual == nil || *got.Income.Usual != 0 {
		t.Fatalf("income usual = %v, want 0", got.Income.Usual)
	}
	if !got.Income.Delta.IsNew || got.Income.Delta.Flag != cashflowFlagNone || got.Income.Delta.Pct != nil {
		t.Errorf("income delta = %+v, want new and uncoloured", got.Income.Delta)
	}
}

func TestCashflowSoFarRoundingHalfAway(t *testing.T) {
	// Two reference months, so the usual value is the sum halved. Negative amounts are
	// refunds, which exercise rounding away from zero on the negative side too.
	tests := []struct {
		name      string
		amounts   [2]int64
		wantUsual int64
	}{
		{"positive half rounds up", [2]int64{1, 2}, 2},
		{"negative half rounds away from zero", [2]int64{-1, -2}, -2},
		{"larger positive half", [2]int64{2, 3}, 3},
		{"larger negative half", [2]int64{-2, -3}, -3},
		{"exact half with zero", [2]int64{1, 0}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := cashflowSoFarData(cashflowSoFarToday, "2026-10-01")
			rows := []cashflowClassified{
				cashflowSoFarSpend("2026-10-10", tt.amounts[0]),
				cashflowSoFarSpend("2026-11-10", tt.amounts[1]),
			}
			got := data.thisMonthSoFar(rows)
			if got.Spending.Usual == nil || *got.Spending.Usual != tt.wantUsual {
				t.Errorf("spending usual = %v, want %d", got.Spending.Usual, tt.wantUsual)
			}
		})
	}
}

func TestCashflowCardDelta(t *testing.T) {
	tests := []struct {
		name         string
		value, usual int64
		higherIsGood bool
		wantFlag     cashflowFlag
		wantIsNew    bool
	}{
		{"exactly +3% is neutral", 1030, 1000, true, cashflowFlagNone, false},
		{"just over +3% income is good", 1031, 1000, true, cashflowFlagGood, false},
		{"just over +3% spending is bad", 1031, 1000, false, cashflowFlagBad, false},
		{"exactly -3% is neutral", 970, 1000, true, cashflowFlagNone, false},
		{"just under -3% income is bad", 969, 1000, true, cashflowFlagBad, false},
		{"just under -3% spending is good", 969, 1000, false, cashflowFlagGood, false},
		{"zero usual is new", 500, 0, true, cashflowFlagNone, true},
		{"negative usual exactly 3% is neutral", -1030, -1000, true, cashflowFlagNone, false},
		{"negative usual falling past 3% income is bad", -1031, -1000, true, cashflowFlagBad, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowCardDelta(tt.value, tt.usual, tt.higherIsGood)
			if got.Flag != tt.wantFlag || got.IsNew != tt.wantIsNew {
				t.Errorf("delta = %+v, want flag %q, new %v", got, tt.wantFlag, tt.wantIsNew)
			}
			if (got.Pct == nil) != got.IsNew {
				t.Errorf("Pct nil = %v, want %v (nil exactly when new)", got.Pct == nil, got.IsNew)
			}
		})
	}
}

func FuzzCashflowCardDelta(f *testing.F) {
	f.Add(int64(1000), int64(1000), true)
	f.Add(int64(1030), int64(1000), true)
	f.Add(int64(-1031), int64(-1000), false)
	f.Add(int64(0), int64(0), false)
	const bound = int64(1e12)
	f.Fuzz(func(t *testing.T, value, usual int64, higherIsGood bool) {
		if value > bound || value < -bound || usual > bound || usual < -bound {
			t.Skip()
		}
		got := cashflowCardDelta(value, usual, higherIsGood)
		if usual == 0 {
			if !got.IsNew || got.Flag != cashflowFlagNone || got.Pct != nil {
				t.Fatalf("usual 0: got %+v, want new and uncoloured", got)
			}
			return
		}
		if got.IsNew || got.Pct == nil {
			t.Fatalf("usual %d: got %+v, want a percentage", usual, got)
		}
		diff := value - usual
		size := usual
		if size < 0 {
			size = -size
		}
		absDiff := diff
		if absDiff < 0 {
			absDiff = -absDiff
		}
		neutral := absDiff*cashflowPctScale <= size*cashflowCardNeutralPct
		switch {
		case neutral && got.Flag != cashflowFlagNone:
			t.Fatalf("value %d usual %d: within band but flag %q", value, usual, got.Flag)
		case !neutral && diff > 0 && higherIsGood && got.Flag != cashflowFlagGood,
			!neutral && diff < 0 && higherIsGood && got.Flag != cashflowFlagBad,
			!neutral && diff > 0 && !higherIsGood && got.Flag != cashflowFlagBad,
			!neutral && diff < 0 && !higherIsGood && got.Flag != cashflowFlagGood:
			t.Fatalf("value %d usual %d higherIsGood %v: flag %q", value, usual, higherIsGood, got.Flag)
		}
	})
}

func TestCashflowSoFarWindowDropsOldestFullMonth(t *testing.T) {
	// Four full months: August is far off, so a window of six would pull it in.
	data := cashflowSoFarData(cashflowSoFarToday, "2026-08-01")
	rows := []cashflowClassified{
		cashflowSoFarSpend("2026-08-10", 90000),
		cashflowSoFarSpend("2026-09-10", 300),
		cashflowSoFarSpend("2026-10-10", 300),
		cashflowSoFarSpend("2026-11-10", 300),
	}
	got := data.thisMonthSoFar(rows)
	if got.MonthsUsed != 3 {
		t.Fatalf("MonthsUsed = %d, want 3", got.MonthsUsed)
	}
	if got.Spending.Usual == nil || *got.Spending.Usual != 300 {
		t.Errorf("spending usual = %v, want 300 (oldest month must be excluded)", got.Spending.Usual)
	}
}

func TestCashflowSoFarIgnoresCommittedRows(t *testing.T) {
	data := cashflowSoFarData(cashflowSoFarToday, "2026-12-01")
	rows := []cashflowClassified{
		cashflowSoFarRow("2026-12-05", 0, bucketCommitted, "", "Food", -5000),
	}
	got := data.thisMonthSoFar(rows)
	if got.Spending.Current != 0 || got.Surplus.Current != 0 || len(got.Categories) != 0 {
		t.Errorf("committed row counted: spending %d, surplus %d, categories %v",
			got.Spending.Current, got.Surplus.Current, got.Categories)
	}
}

func TestCashflowSoFarUnparseableTodayEmptyCategories(t *testing.T) {
	got := cashflowData{Today: "not-a-date"}.thisMonthSoFar(nil)
	if got.Categories == nil || len(got.Categories) != 0 {
		t.Errorf("Categories = %v, want an empty non-nil map", got.Categories)
	}
}

func TestCashflowSoFarDropsCancelledCategory(t *testing.T) {
	// Food was charged in September and refunded in October, so its usual is zero and
	// nothing is spent this month.
	data := cashflowSoFarData(cashflowSoFarToday, cashflowSoFarFirstAll)
	rows := []cashflowClassified{
		cashflowSoFarSpend("2026-09-10", 300),
		cashflowSoFarSpend("2026-10-10", -300),
	}
	got := data.thisMonthSoFar(rows)
	if _, ok := got.Categories["Food"]; ok {
		t.Errorf("Food kept with zero current and usual: %+v", got.Categories["Food"])
	}
}

func ptrInt64(v int64) *int64 { return &v }

func TestCashflowSoFarInvestedAppliedMinusRedeemedIsNet(t *testing.T) {
	data := cashflowSoFarData(cashflowSoFarToday, "2026-12-01")
	rows := []cashflowClassified{
		cashflowSoFarRow("2026-12-03", 0, bucketMove, subInvestmentIn, "", -30000),
		cashflowSoFarRow("2026-12-22", 0, bucketMove, subInvestmentIn, "", -90000),
		cashflowSoFarRow("2026-12-10", 0, bucketMove, subInvestmentOut, "", 12000),
		cashflowSoFarRow("2026-12-21", 0, bucketMove, subInvestmentOut, "", 500),
		cashflowSoFarRow("2026-12-22", 0, bucketMove, subInvestmentOut, "", 7000),
		cashflowSoFarRow("2026-12-05", 0, bucketMove, subLiquidityIn, "", -700000),
		cashflowSoFarRow("2026-12-06", 0, bucketMove, subLiquidityOut, "", 40000),
	}
	got := data.thisMonthSoFar(rows)
	if got.InvestedAppliedCents != 30000 || got.InvestedRedeemedCents != 12500 {
		t.Fatalf("applied %d redeemed %d, want 30000 and 12500", got.InvestedAppliedCents, got.InvestedRedeemedCents)
	}
	if got.InvestedAppliedCents-got.InvestedRedeemedCents != got.InvestedNet.Current {
		t.Errorf("applied - redeemed = %d, invested net = %d", got.InvestedAppliedCents-got.InvestedRedeemedCents, got.InvestedNet.Current)
	}
	model := cashflowThisMonthModel(got)
	if model.InvestedAppliedCents != 30000 || model.InvestedRedeemedCents != 12500 {
		t.Errorf("model applied %d redeemed %d, want 30000 and 12500", model.InvestedAppliedCents, model.InvestedRedeemedCents)
	}
}

func TestCashflowSoFarInvestedZeroWhenNoMove(t *testing.T) {
	data := cashflowSoFarData(cashflowSoFarToday, "2026-12-01")
	got := data.thisMonthSoFar([]cashflowClassified{cashflowSoFarIncome("2026-12-01", 500)})
	model := cashflowThisMonthModel(got)
	if model.InvestedAppliedCents != 0 || model.InvestedRedeemedCents != 0 {
		t.Errorf("applied %d redeemed %d, want 0 and 0", model.InvestedAppliedCents, model.InvestedRedeemedCents)
	}
}
