package services

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// Fake data only. The dataset comes from cashflowTotalsDataset, which uses testfixture.

const (
	cashflowRealDataHealthyAccounts = 2
	cashflowRealDataPlantedCount    = 1
	cashflowRealDataLineCount       = 9
	cashflowRealDataSummaryErrText  = "fake summary error text 7"
	cashflowRealDataConservationTag = "conservation: FAIL"
	cashflowRealDataSplitTag        = "split identity: FAIL"
	cashflowRealDataSummaryTag      = "summary built: FAIL"
)

// cashflowRealDataLineRE allows only the fixed report templates: fixed words, PASS/FAIL, and digits.
var cashflowRealDataLineRE = regexp.MustCompile(`^(` +
	`accounts in scope: ([0-9]+|FAIL \(0\))` +
	`|in-scope rows: ([0-9]+|FAIL \(0\))` +
	`|classified rows: [0-9]+` +
	`|conservation: (PASS|FAIL) \(account-months checked: [0-9]+, mismatches: [0-9]+\)` +
	`|classified rows equal in-scope rows: (PASS|FAIL)` +
	`|split identity: (PASS|FAIL) \(months checked: [0-9]+, failures: [0-9]+\)` +
	`|category totals equal spending in the category window: (PASS|FAIL) \(failures: [0-9]+\)` +
	`|summary built: (PASS|FAIL)` +
	`|overall: (PASS|FAIL)` +
	`)$`)

type cashflowRealDataPieces struct {
	d       cashflowData
	rows    []cashflowClassified
	raw     map[cashflowAccountMonth]cashflowSum
	inScope int
	summary models.CashflowSummary
}

func cashflowRealDataLoad(t *testing.T, svc *Service) cashflowRealDataPieces {
	t.Helper()
	ctx := context.Background()
	d, err := svc.loadCashflow(ctx)
	if err != nil {
		t.Fatalf("load cashflow: %v", err)
	}
	raw, err := svc.cashflowRawSums(ctx)
	if err != nil {
		t.Fatalf("raw sums: %v", err)
	}
	inScope, err := svc.cashflowRealDataInScopeRows(ctx)
	if err != nil {
		t.Fatalf("in-scope rows: %v", err)
	}
	summary, err := svc.CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	return cashflowRealDataPieces{d: d, rows: d.classifyAll(), raw: raw, inScope: inScope, summary: summary}
}

func (p cashflowRealDataPieces) check() cashflowRealDataResult {
	return cashflowRealDataCheck(p.d, p.rows, p.raw, p.inScope, p.summary, nil)
}

// Planted rows: an unknown bucket and a dropped row must each fail the row-count check.
func TestCashflowRealDataPlantedRowMismatch(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	base := cashflowRealDataLoad(t, svc).check()
	if base.ClassifiedRows != base.InScopeRows {
		t.Fatalf("healthy fixture classified %d of %d rows", base.ClassifiedRows, base.InScopeRows)
	}
	cases := []struct {
		name  string
		plant func(p *cashflowRealDataPieces)
	}{
		{"unknown bucket", func(p *cashflowRealDataPieces) {
			p.rows[0].Result.Bucket = cashflowTotalsUnknown
		}},
		{"row dropped", func(p *cashflowRealDataPieces) {
			p.rows = p.rows[1:]
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := cashflowRealDataLoad(t, svc)
			tc.plant(&p)
			r := p.check()
			lines := cashflowRealDataAssertLines(t, r)
			if r.pass() {
				t.Fatal("planted row mismatch reported pass")
			}
			if !cashflowRealDataHasLine(lines, "classified rows equal in-scope rows: FAIL") {
				t.Fatalf("row line is not FAIL: %v", lines)
			}
		})
	}
}

// cashflowRealDataAssertLines checks the line count and that every line matches a fixed template.
// Failure messages carry the line index only.
func cashflowRealDataAssertLines(t *testing.T, r cashflowRealDataResult) []string {
	t.Helper()
	lines := r.lines()
	if len(lines) != cashflowRealDataLineCount {
		t.Fatalf("report has %d lines, want %d", len(lines), cashflowRealDataLineCount)
	}
	for i, l := range lines {
		if !cashflowRealDataLineRE.MatchString(l) {
			t.Fatalf("report line %d does not match a fixed template", i)
		}
	}
	return lines
}

func cashflowRealDataHasLine(lines []string, prefix string) bool {
	for _, l := range lines {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

func TestCashflowRealDataHealthyFixture(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	r, err := cashflowRealDataReport(context.Background(), svc)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	lines := cashflowRealDataAssertLines(t, r)
	if !r.pass() {
		t.Fatalf("healthy fixture did not pass: %v", lines)
	}
	if r.Accounts != cashflowRealDataHealthyAccounts {
		t.Fatalf("accounts in scope = %d, want %d", r.Accounts, cashflowRealDataHealthyAccounts)
	}
	if r.InScopeRows != cashflowTotalsRows {
		t.Fatalf("in-scope rows = %d, want %d", r.InScopeRows, cashflowTotalsRows)
	}
	if r.ClassifiedRows != r.InScopeRows {
		t.Fatalf("classified rows = %d, want %d", r.ClassifiedRows, r.InScopeRows)
	}
	if r.AccountMonthsChecked == 0 || r.MonthsChecked == 0 {
		t.Fatalf("healthy fixture checked nothing: account-months %d, months %d", r.AccountMonthsChecked, r.MonthsChecked)
	}
	if r.ConservationMismatches != 0 || r.SplitFailures != 0 || r.CategoryTotalFailures != 0 || r.SummaryFailed {
		t.Fatalf("healthy fixture has failures: %v", lines)
	}
}

func TestCashflowRealDataPlantedConservation(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	base := cashflowRealDataLoad(t, svc).check()

	cases := []struct {
		name  string
		plant func(p *cashflowRealDataPieces)
	}{
		{"raw row missing", func(p *cashflowRealDataPieces) {
			p.raw = maps.Clone(p.raw)
			for k := range cashflowClassifiedSums(p.rows) {
				if _, ok := p.raw[k]; ok {
					delete(p.raw, k)
					return
				}
			}
		}},
		{"classified cents tampered", func(p *cashflowRealDataPieces) {
			for i := range p.rows {
				if cashflowKnownBuckets[p.rows[i].Result.Bucket] {
					p.rows[i].Result.Cents++
					return
				}
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := cashflowRealDataLoad(t, svc)
			tc.plant(&p)
			r := p.check()
			lines := cashflowRealDataAssertLines(t, r)
			if want := base.ConservationMismatches + cashflowRealDataPlantedCount; r.ConservationMismatches != want {
				t.Fatalf("mismatches = %d, want %d", r.ConservationMismatches, want)
			}
			if r.pass() {
				t.Fatal("planted conservation failure reported pass")
			}
			if !cashflowRealDataHasLine(lines, cashflowRealDataConservationTag) {
				t.Fatalf("conservation line is not FAIL: %v", lines)
			}
		})
	}
}

func TestCashflowRealDataPlantedSplit(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	cases := []struct {
		name  string
		plant func(s *models.CashflowSummary) bool
	}{
		{"window month", func(s *models.CashflowSummary) bool {
			if len(s.Months) == 0 {
				return false
			}
			s.Months[0].LeftInAccountsCents++
			return true
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := cashflowRealDataLoad(t, svc)
			if !tc.plant(&p.summary) {
				t.Fatal("fixture has no month to tamper")
			}
			r := p.check()
			lines := cashflowRealDataAssertLines(t, r)
			if r.SplitFailures != cashflowRealDataPlantedCount {
				t.Fatalf("split failures = %d, want %d", r.SplitFailures, cashflowRealDataPlantedCount)
			}
			if r.pass() {
				t.Fatal("planted split failure reported pass")
			}
			if !cashflowRealDataHasLine(lines, cashflowRealDataSplitTag) {
				t.Fatalf("split line is not FAIL: %v", lines)
			}
		})
	}
}

// The fixture has no full months, so the output path is checked on a synthetic summary.
func TestCashflowRealDataSplitCoversOutputMonths(t *testing.T) {
	balanced := models.CashflowOutputMonth{Month: cashflowTotalsMonth, SurplusCents: 10, InvestedNetCents: 4, IntoLiquidityNetCents: 3, LeftInAccountsCents: 3}
	broken := balanced
	broken.LeftInAccountsCents++
	cases := []struct {
		name     string
		month    models.CashflowOutputMonth
		failures int
	}{
		{"balanced", balanced, 0},
		{"broken", broken, cashflowRealDataPlantedCount},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := models.CashflowSummary{Outputs: models.CashflowOutputs{Months: []models.CashflowOutputMonth{tc.month}}}
			checked, failures := cashflowRealDataSplit(s)
			if checked != 1 || failures != tc.failures {
				t.Fatalf("checked %d, failures %d; want checked 1, failures %d", checked, failures, tc.failures)
			}
		})
	}
}

func TestCashflowRealDataSummaryErrorIsFailWithoutText(t *testing.T) {
	p := cashflowRealDataLoad(t, cashflowTotalsDataset(t))
	r := cashflowRealDataCheck(p.d, p.rows, p.raw, p.inScope, models.CashflowSummary{}, errors.New(cashflowRealDataSummaryErrText))
	lines := cashflowRealDataAssertLines(t, r)
	if !r.SummaryFailed || r.pass() {
		t.Fatal("summary error did not fail the report")
	}
	if !cashflowRealDataHasLine(lines, cashflowRealDataSummaryTag) {
		t.Fatalf("summary line is not FAIL: %v", lines)
	}
	for i, l := range lines {
		if strings.Contains(l, cashflowRealDataSummaryErrText) || strings.Contains(l, "fake") {
			t.Fatalf("report line %d carries error text", i)
		}
	}
}

// An empty scope must fail rather than pass every check vacuously.
func TestCashflowRealDataEmptyScopeFails(t *testing.T) {
	cases := []struct {
		name     string
		setup    func(t *testing.T) *Service
		wantLine string
	}{
		{"empty database", func(t *testing.T) *Service {
			return cashflowLoadService(t, []string{cashflowLoadItem}, nil)
		}, "accounts in scope: FAIL (0)"},
		{"account without rows", func(t *testing.T) *Service {
			svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
			cashflowLoadAccount(t, svc, cashflowTotalsBankID, cashflowLoadItem, accountTypeBank, "", nil, nil)
			return svc
		}, "in-scope rows: FAIL (0)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := cashflowRealDataReport(context.Background(), tc.setup(t))
			if err != nil {
				t.Fatalf("report: %v", err)
			}
			lines := cashflowRealDataAssertLines(t, r)
			if r.pass() {
				t.Fatal("empty scope reported pass")
			}
			if !cashflowRealDataHasLine(lines, tc.wantLine) {
				t.Fatalf("missing FAIL line for empty scope: %v", lines)
			}
		})
	}
}

func TestCashflowRealDataLineTemplateRejectsValues(t *testing.T) {
	bad := []string{
		"spending: 12.34",
		"surplus: R$ 10",
		"in-scope rows: fake-tot-001",
		"conservation: PASS (account-months checked: 3, mismatches: 0) 1000",
		"summary built: FAIL: cash flow summary unavailable",
	}
	for _, l := range bad {
		if cashflowRealDataLineRE.MatchString(l) {
			t.Fatalf("template accepted a line with values or names: %d characters", len(l))
		}
	}
}
