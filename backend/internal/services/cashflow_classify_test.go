package services

import (
	"fmt"
	"math"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

func cashflowTestRow(date, typ string, amount float64, brl *float64) cashflowRow {
	return cashflowRow{
		ID:                    "cf-row",
		AccountID:             "cf-account",
		Date:                  date,
		Description:           testfixture.Description("cashflow row"),
		Type:                  typ,
		Status:                "POSTED",
		Amount:                amount,
		AmountAccountCurrency: brl,
	}
}

func cashflowTestF64(v float64) *float64 { return &v }

func cashflowTestInt(v int) *int { return &v }

func TestCashflowCents(t *testing.T) {
	tests := []struct {
		name        string
		accountType string
		row         cashflowRow
		want        int64
	}{
		{
			name:        "brl amount used when present, foreign amount ignored",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 100.00, cashflowTestF64(512.34)),
			want:        51234,
		},
		{
			name:        "amount used when brl amount absent",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 45.50, nil),
			want:        4550,
		},
		{
			name:        "rounds 1.25 to 125 cents",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 0, cashflowTestF64(1.25)),
			want:        125,
		},
		{
			name:        "rounds 19.999 up to 2000 cents",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 0, cashflowTestF64(19.999)),
			want:        2000,
		},
		{
			name:        "rounds -19.999 away from zero to -2000 cents",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "DEBIT", 0, cashflowTestF64(-19.999)),
			want:        -2000,
		},
		{
			name:        "bank debit stored negative stays negative",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "DEBIT", -30.00, nil),
			want:        -3000,
		},
		{
			name:        "card purchase stored positive becomes negative",
			accountType: "CREDIT",
			row:         cashflowTestRow("2026-05-15", "DEBIT", 50.00, nil),
			want:        -5000,
		},
		{
			name:        "card payment stored negative becomes positive",
			accountType: "CREDIT",
			row:         cashflowTestRow("2026-05-15", "CREDIT", -200.00, nil),
			want:        20000,
		},
		{
			name:        "card sign applies to brl amount",
			accountType: "CREDIT",
			row:         cashflowTestRow("2026-05-15", "DEBIT", 100.00, cashflowTestF64(512.34)),
			want:        -51234,
		},
		{
			name:        "zero amount stays zero",
			accountType: "CREDIT",
			row:         cashflowTestRow("2026-05-15", "DEBIT", 0, nil),
			want:        0,
		},
		{
			name:        "1.005 rounds half up to 101 cents",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 0, cashflowTestF64(1.005)),
			want:        101,
		},
		{
			name:        "-1.005 rounds half away from zero to -101 cents",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "DEBIT", 0, cashflowTestF64(-1.005)),
			want:        -101,
		},
		{
			name:        "0.285 rounds half up to 29 cents",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 0, cashflowTestF64(0.285)),
			want:        29,
		},
		{
			name:        "1.015 rounds half up to 102 cents",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 0, cashflowTestF64(1.015)),
			want:        102,
		},
		{
			name:        "2.675 rounds half up to 268 cents",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 0, cashflowTestF64(2.675)),
			want:        268,
		},
		{
			name:        "0.004 rounds down to zero",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 0, cashflowTestF64(0.004)),
			want:        0,
		},
		{
			name:        "-0.004 rounds to zero",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "DEBIT", 0, cashflowTestF64(-0.004)),
			want:        0,
		},
		{
			name:        "negative zero is zero",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "DEBIT", 0, cashflowTestF64(math.Copysign(0, -1))),
			want:        0,
		},
		{
			name:        "large amount keeps every centavo",
			accountType: "BANK",
			row:         cashflowTestRow("2026-05-15", "CREDIT", 0, cashflowTestF64(1234567.89)),
			want:        123456789,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyCashflow(cashflowInput{Row: tt.row, AccountType: tt.accountType})
			if got.Cents != tt.want {
				t.Fatalf("Cents = %d, want %d", got.Cents, tt.want)
			}
		})
	}
}

func TestCashflowCentavosRoundTrip(t *testing.T) {
	for n := int64(-100000); n <= 100000; n++ {
		amount := float64(n) / 100
		if got := cashflowCentavos(amount); got != n {
			t.Fatalf("cashflowCentavos(%v) = %d, want %d", amount, got, n)
		}
	}
}

func TestCashflowEffectiveMonth(t *testing.T) {
	tests := []struct {
		name      string
		date      string
		override  *cashflowOverride
		wantMonth string
		wantDate  string
	}{
		{name: "nil override keeps month", date: "2026-05-15", wantMonth: "2026-05", wantDate: "2026-05-15"},
		{name: "offset 0 keeps month", date: "2026-05-15", override: &cashflowOverride{MonthOffset: cashflowTestInt(0)}, wantMonth: "2026-05", wantDate: "2026-05-15"},
		{name: "offset -1 moves back one month", date: "2026-05-15", override: &cashflowOverride{MonthOffset: cashflowTestInt(-1)}, wantMonth: "2026-04", wantDate: "2026-04-15"},
		{name: "offset +1 moves forward one month", date: "2026-05-15", override: &cashflowOverride{MonthOffset: cashflowTestInt(1)}, wantMonth: "2026-06", wantDate: "2026-06-15"},
		{name: "january -1 goes to previous december", date: "2026-01-15", override: &cashflowOverride{MonthOffset: cashflowTestInt(-1)}, wantMonth: "2025-12", wantDate: "2025-12-15"},
		{name: "december +1 goes to next january", date: "2026-12-15", override: &cashflowOverride{MonthOffset: cashflowTestInt(1)}, wantMonth: "2027-01", wantDate: "2027-01-15"},
		{name: "jan 31 +1 clamps to 28 feb in non-leap year", date: "2027-01-31", override: &cashflowOverride{MonthOffset: cashflowTestInt(1)}, wantMonth: "2027-02", wantDate: "2027-02-28"},
		{name: "jan 31 +1 clamps to 29 feb in leap year", date: "2028-01-31", override: &cashflowOverride{MonthOffset: cashflowTestInt(1)}, wantMonth: "2028-02", wantDate: "2028-02-29"},
		{name: "mar 31 -1 clamps to 28 feb", date: "2027-03-31", override: &cashflowOverride{MonthOffset: cashflowTestInt(-1)}, wantMonth: "2027-02", wantDate: "2027-02-28"},
		{name: "invalid offset 2 treated as 0", date: "2026-05-15", override: &cashflowOverride{MonthOffset: cashflowTestInt(2)}, wantMonth: "2026-05", wantDate: "2026-05-15"},
		{name: "invalid offset -2 treated as 0", date: "2026-05-15", override: &cashflowOverride{MonthOffset: cashflowTestInt(-2)}, wantMonth: "2026-05", wantDate: "2026-05-15"},
		{name: "unparseable date gives empty month and date", date: "2026-13-45", override: &cashflowOverride{MonthOffset: cashflowTestInt(1)}, wantMonth: "", wantDate: ""},
		{name: "empty date gives empty month and date", date: "", wantMonth: "", wantDate: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyCashflow(cashflowInput{
				Row:         cashflowTestRow(tt.date, "DEBIT", -10.00, nil),
				AccountType: "BANK",
				Override:    tt.override,
			})
			if got.EffectiveMonth != tt.wantMonth || got.EffectiveDate != tt.wantDate {
				t.Fatalf("effective = (%q, %q), want (%q, %q)", got.EffectiveMonth, got.EffectiveDate, tt.wantMonth, tt.wantDate)
			}
		})
	}
}

func TestCashflowUnknownCategoryPositiveCredit(t *testing.T) {
	row := cashflowTestRow("2026-05-15", "CREDIT", 45.50, nil)
	row.PluggyCategoryID = "cf-unknown"
	got := classifyCashflow(cashflowInput{Row: row, AccountType: "BANK"})
	if got.Bucket != bucketSpending || got.Category != "Uncategorized" || got.ReviewReason != "uncategorized" {
		t.Fatalf("got bucket %q category %q reason %q", got.Bucket, got.Category, got.ReviewReason)
	}
	if got.Cents != 4550 {
		t.Fatalf("Cents = %d, want 4550", got.Cents)
	}
}

func TestCashflowUnknownCategoryIsUncategorized(t *testing.T) {
	tests := []struct {
		name       string
		categoryID string
		classes    map[string]cashflowClassEntry
		override   *cashflowOverride
	}{
		{name: "empty category id with nil classes and nil override", categoryID: "", classes: nil, override: nil},
		{name: "empty category id with empty classes", categoryID: "", classes: map[string]cashflowClassEntry{}, override: nil},
		{name: "unknown category id with nil classes", categoryID: "cf-unknown", classes: nil, override: nil},
		{name: "unknown category id with empty classes", categoryID: "cf-unknown", classes: map[string]cashflowClassEntry{}, override: nil},
		{name: "unknown category id with empty override", categoryID: "cf-unknown", classes: nil, override: &cashflowOverride{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := cashflowTestRow("2026-05-15", "DEBIT", -10.00, nil)
			row.PluggyCategoryID = tt.categoryID
			got := classifyCashflow(cashflowInput{
				Row:         row,
				AccountType: "BANK",
				Override:    tt.override,
				Classes:     tt.classes,
			})
			if got.Category != "Uncategorized" {
				t.Fatalf("Category = %q, want %q", got.Category, "Uncategorized")
			}
			if got.ReviewReason != "uncategorized" {
				t.Fatalf("ReviewReason = %q, want %q", got.ReviewReason, "uncategorized")
			}
			if got.Bucket != bucketSpending {
				t.Fatalf("Bucket = %q, want %q", got.Bucket, bucketSpending)
			}
		})
	}
}

func FuzzCashflowEffectiveDate(f *testing.F) {
	f.Add("2028-01-31", 1)
	f.Add("2027-03-31", -1)
	f.Add("2026-12-31", 2)
	f.Add("2026-12-15", 1)
	f.Add("2027-01-01", -1)
	f.Add("2024-02-29", 0)
	f.Add("2026-13-45", 1)
	f.Fuzz(func(t *testing.T, date string, offset int) {
		got := classifyCashflow(cashflowInput{
			Row:         cashflowTestRow(date, "DEBIT", -10.00, nil),
			AccountType: "BANK",
			Override:    &cashflowOverride{MonthOffset: &offset},
		})
		d, err := time.Parse("2006-01-02", date)
		if err != nil {
			if got.EffectiveMonth != "" || got.EffectiveDate != "" {
				t.Fatalf("unparseable date %q gave (%q, %q)", date, got.EffectiveMonth, got.EffectiveDate)
			}
			return
		}
		step := 0
		if offset == -1 || offset == 1 {
			step = offset
		}
		total := d.Year()*12 + int(d.Month()) - 1 + step
		if total < 0 || total/12 > 9999 {
			return
		}
		year, month := total/12, total%12+1
		lastDay := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
		day := min(d.Day(), lastDay)
		wantMonth := fmt.Sprintf("%04d-%02d", year, month)
		wantDate := fmt.Sprintf("%s-%02d", wantMonth, day)
		if got.EffectiveMonth != wantMonth || got.EffectiveDate != wantDate {
			t.Fatalf("date %q offset %d: effective (%q, %q), want (%q, %q)",
				date, offset, got.EffectiveMonth, got.EffectiveDate, wantMonth, wantDate)
		}
	})
}
