package connector

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/models"
)

func TestMCPSpendingByCategoryFailsWithFixedText(t *testing.T) {
	logs := &lockedBuffer{}
	reader := fakeReader{err: errors.New("mkrsecret")}
	cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(logs, "", 0), reader))
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: toolSpendingByCategory})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if text := res.Content[0].(*mcp.TextContent).Text; !res.IsError || text != textInternalError {
		t.Errorf("error = %v, %q; want the fixed internal error", res.IsError, text)
	}
	if strings.Contains(logs.String(), "mkrsecret") {
		t.Errorf("log carries the reader's error: %q", logs.String())
	}
}

// Without these an agent can swap the two averages or compare a partial month with a full one.
func TestMCPSpendingByCategoryDescriptionExplainsFields(t *testing.T) {
	for _, want := range []string{
		"This month is incomplete: it runs only through through_day.",
		"page_average is the average of the months in page_average_spending.months, the latest full ones.",
		"review_average is the average of the months in review_average_spending.months_averaged",
		"leaving that month out",
		"null means unknown",
	} {
		if !strings.Contains(descSpendingByCategory, want) {
			t.Errorf("description lacks %q", want)
		}
	}
}

// Each figure the result can return is made negative on its own.
func TestMCPSpendingByCategoryNotes(t *testing.T) {
	total := int64(100)
	trend := func(average, month int64) models.CashflowSummary {
		return models.CashflowSummary{Categories: models.CashflowCategories{
			MonthsUsed: 1, Months: []string{"2026-11"},
			Categories: []models.CashflowCategoryTrend{{
				Category: "a", AverageCents: average,
				Months: []models.CashflowCategoryMonth{{Month: "2026-11", Cents: month}},
			}},
		}}
	}
	now := models.CashflowSummary{ThisMonth: models.CashflowThisMonth{
		Categories: []models.CashflowThisMonthCategory{{Category: "a", CurrentCents: -1}},
	}}
	review := &models.ReviewAverage{TotalCents: &total, CategoriesCents: map[string]int64{"b": -1}}
	// This tool returns neither bills nor invested amounts, so it has no note about them.
	other := trend(1, 1)
	other.Bills, other.InvestedUnreliable = []models.CashflowBill{{}}, true
	tests := []struct {
		name     string
		data     models.Cashflow
		negative bool
	}{
		{"nothing negative", models.Cashflow{Summary: other}, false},
		{"a month", models.Cashflow{Summary: trend(1, -1)}, true},
		{"the page average", models.Cashflow{Summary: trend(-1, 1)}, true},
		{"this month", models.Cashflow{Summary: now}, true},
		{"the review average", models.Cashflow{ReviewAverage: review}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := []string{notePartialMonth, noteMoves}
			if tt.negative {
				want = append(want, noteNegativeCategory)
			}
			if got := buildSpending(tt.data).Notes; !slices.Equal(got, want) {
				t.Errorf("notes = %q, want %q", got, want)
			}
		})
	}
}
