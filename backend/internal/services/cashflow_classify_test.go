package services

import (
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

// FuzzCashflowEffectiveDate checks that any parseable date yields a month
// that prefixes its effective date, and that the effective day never exceeds
// the month's length.
func FuzzCashflowEffectiveDate(f *testing.F) {
	f.Add("2028-01-31", 1)
	f.Add("2027-03-31", -1)
	f.Add("2026-12-31", 2)
	f.Fuzz(func(t *testing.T, date string, offset int) {
		got := classifyCashflow(cashflowInput{
			Row:         cashflowTestRow(date, "DEBIT", -10.00, nil),
			AccountType: "BANK",
			Override:    &cashflowOverride{MonthOffset: &offset},
		})
		if got.EffectiveDate == "" {
			return
		}
		d, err := time.Parse("2006-01-02", got.EffectiveDate)
		if err != nil {
			t.Fatalf("EffectiveDate %q does not parse: %v", got.EffectiveDate, err)
		}
		if d.Format("2006-01") != got.EffectiveMonth {
			t.Fatalf("EffectiveMonth %q does not match EffectiveDate %q", got.EffectiveMonth, got.EffectiveDate)
		}
		lastDay := d.AddDate(0, 1, -d.Day()).Day()
		if d.Day() > lastDay {
			t.Fatalf("day %d exceeds month length %d", d.Day(), lastDay)
		}
	})
}
