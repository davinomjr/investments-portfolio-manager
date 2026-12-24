package cashflowfake

import (
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// The income scenario adds, to this month, salary, RSU and other income, the negative income
// row and the pending row moved back from next month. The deltas are the centavos the scenario
// writes, so the healthy data is subtracted out.
func TestIncomeScenarioAddsThisMonthSources(t *testing.T) {
	healthy := dataScenarioSummary(t, ScenarioHealthy)
	income := dataScenarioSummary(t, ScenarioIncome)

	tests := []struct {
		name      string
		got, want int64
	}{
		{"salary", income.ThisMonth.SalaryCents - healthy.ThisMonth.SalaryCents, incomeSalaryCents},
		{"rsu", income.ThisMonth.RSUCents - healthy.ThisMonth.RSUCents, incomeRSUCents},
		{"other income, with the negative row and the moved row", income.ThisMonth.OtherIncomeCents - healthy.ThisMonth.OtherIncomeCents,
			incomeOtherCents + incomeNegCents + incomeMovedCents},
		{"other categories: figure minus the three sources", otherCategories(income) - otherCategories(healthy),
			incomeLeisureCents},
		{"figure", income.ThisMonth.Income.CurrentCents - healthy.ThisMonth.Income.CurrentCents,
			incomeSalaryCents + incomeRSUCents + incomeOtherCents + incomeNegCents + incomeLeisureCents + incomeMovedCents},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s changed by %d, want %d", tt.name, tt.got, tt.want)
		}
	}
}

// otherCategories is the figure minus the three source groups, the fourth group's total.
func otherCategories(s models.CashflowSummary) int64 {
	return s.ThisMonth.Income.CurrentCents - s.ThisMonth.SalaryCents - s.ThisMonth.RSUCents - s.ThisMonth.OtherIncomeCents
}

// The last full month gets salary and RSU, and nothing else from the income scenario.
func TestIncomeScenarioAddsLastFullMonth(t *testing.T) {
	now := time.Now().In(brt)
	lastFull := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, brt).Format("2006-01")

	healthy := dataScenarioSummary(t, ScenarioHealthy)
	income := dataScenarioSummary(t, ScenarioIncome)

	before, okBefore := healthy.MonthReview[lastFull]
	after, okAfter := income.MonthReview[lastFull]
	if !okBefore || !okAfter {
		t.Fatalf("month review for %s missing: healthy=%v income=%v", lastFull, okBefore, okAfter)
	}
	tests := []struct {
		name      string
		got, want int64
	}{
		{"salary", after.Income.SalaryCents - before.Income.SalaryCents, incomeSalaryCents},
		{"rsu", after.Income.RSUCents - before.Income.RSUCents, incomeRSUCents},
		{"other income", after.Income.OtherIncomeCents - before.Income.OtherIncomeCents, 0},
		{"total", after.Income.TotalCents - before.Income.TotalCents, incomeSalaryCents + incomeRSUCents},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("last full month %s changed by %d, want %d", tt.name, tt.got, tt.want)
		}
	}
}

func TestParseScenarioIncome(t *testing.T) {
	got, err := ParseScenario("income")
	if err != nil || got != ScenarioIncome {
		t.Fatalf("got %q, %v; want %q", got, err, ScenarioIncome)
	}
}
