package connector

import (
	"context"
	"errors"
	"log"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/models"
)

type fakeReader struct {
	data models.Cashflow
	err  error
}

func (f fakeReader) Cashflow(context.Context) (models.Cashflow, error) {
	return f.data, f.err
}

func TestMCPCashFlowOverviewFailsWithFixedText(t *testing.T) {
	huge := models.Cashflow{Summary: models.CashflowSummary{ThisMonth: models.CashflowThisMonth{
		Categories: []models.CashflowThisMonthCategory{{Category: strings.Repeat("a", maxResultChars)}},
	}}}
	tests := []struct {
		name   string
		reader fakeReader
	}{
		{"reader error", fakeReader{err: errors.New("mkrsecret")}},
		{"result over the size limit", fakeReader{data: huge}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := &lockedBuffer{}
			cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(logs, "", 0), tt.reader))
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: toolCashFlowOverview})
			if err != nil {
				t.Fatalf("call: %v", err)
			}
			text := res.Content[0].(*mcp.TextContent).Text
			if !res.IsError || text != textInternalError {
				t.Errorf("error = %v, text of %d characters; want the fixed internal error", res.IsError, len(text))
			}
			if strings.Contains(logs.String(), "mkrsecret") {
				t.Errorf("log carries the reader's error: %q", logs.String())
			}
		})
	}
}

// Without these an agent can read a month with no data as one with no spending.
func TestMCPCashFlowOverviewDescriptionExplainsFields(t *testing.T) {
	for _, want := range []string{
		"A month with full false is incomplete, and its zeros can mean no data.",
		"usual is the average of up to 3 last full months, each cut at the same day.",
		"coverage_months is the emergency reserve divided by the page's average spending.",
		"Income can include amounts outside salary, rsu and other_income.",
	} {
		if !strings.Contains(descCashFlowOverview, want) {
			t.Errorf("description lacks %q", want)
		}
	}
}
