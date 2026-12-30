package connector

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/models"
)

const (
	commitBadNext = `argument "next" must be a next value from an earlier result: letters, digits, - or _, up to 200 characters`
	commitArgs    = "get_commitments takes: next (a next value from an earlier result: letters, digits, - or _, up to 200 characters)"
)

// commitReader returns whatever data holds at the time of the call.
type commitReader struct{ data *models.Cashflow }

func (r commitReader) Cashflow(context.Context) (models.Cashflow, error) {
	return *r.data, nil
}

func commitCall(t *testing.T, cs *mcp.ClientSession, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: toolCommitments, Arguments: args})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	return resultText(t, res), res.IsError
}

// commitManyBills has one bill per due date, more than one page holds.
func commitManyBills(n int) *models.Cashflow {
	stops := "2026-12-18"
	data := &models.Cashflow{
		Summary:       models.CashflowSummary{Status: models.CashflowStatus{Stale: true, DataStopsAt: &stops}},
		AccountLabels: []models.AccountLabel{{ID: "mkr-account", Label: "Card"}},
	}
	for i := range n {
		total := int64(i)
		data.Summary.Bills = append(data.Summary.Bills, models.CashflowBill{
			BillID: "mkr-bill", AccountID: "mkr-account", Card: "mkr-raw-card",
			DueDate: fmt.Sprintf("bill-%05d", i), Status: "closed", TotalCents: &total,
		})
	}
	return data
}

func commitDues(t *testing.T, text string) []string {
	t.Helper()
	var dues []string
	for _, s := range decodePage(t, text).Sections {
		for _, r := range s.Rows {
			dues = append(dues, r["due_date"].(string))
		}
	}
	return dues
}

func TestMCPCommitmentsReadsEveryPage(t *testing.T) {
	const bills = 2500
	data := commitManyBills(bills)
	cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(&lockedBuffer{}, "", 0), commitReader{data}))

	var got []string
	var args map[string]any
	pages := 0
	for pages < bills {
		text, failed := commitCall(t, cs, args)
		if failed || len(text) >= maxResultChars {
			t.Fatalf("failed = %v, %d characters", failed, len(text))
		}
		if strings.Contains(text, "mkr") {
			t.Fatalf("page carries an id or a raw card name")
		}
		v := decodePage(t, text)
		if v.DataChanged {
			t.Fatalf("unchanged data reported as changed")
		}
		for _, want := range []string{`"currency":"BRL"`, `"data_stops_at":"2026-12-18"`, `"totals":`, noteBillsInstallment, "The data is stale."} {
			if !strings.Contains(text, want) {
				t.Errorf("page %d lacks %q", pages, want)
			}
		}
		got = append(got, commitDues(t, text)...)
		pages++
		if v.Next == "" {
			break
		}
		args = map[string]any{"next": v.Next}
	}
	if pages < 2 {
		t.Fatalf("read %d pages, want more than one", pages)
	}
	want := make([]string, bills)
	for i := range want {
		want[i] = fmt.Sprintf("bill-%05d", i)
	}
	if !slices.Equal(got, want) {
		t.Errorf("read %d rows, want each of %d once in order", len(got), bills)
	}
}

func TestMCPCommitmentsReportsChangeBetweenPages(t *testing.T) {
	data := commitManyBills(2500)
	cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(&lockedBuffer{}, "", 0), commitReader{data}))
	first, _ := commitCall(t, cs, nil)
	next := decodePage(t, first).Next
	if next == "" {
		t.Fatal("first page has no next")
	}
	data.Summary.Bills[0].TotalCents = nil
	text, failed := commitCall(t, cs, map[string]any{"next": next})
	v := decodePage(t, text)
	if failed || !v.DataChanged || len(v.Sections) != 0 || v.Note != wantNoteStartAgain {
		t.Errorf("after a change: failed %v, %.200s", failed, text)
	}
}

func TestMCPCommitmentsRefusesBadArguments(t *testing.T) {
	cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(&lockedBuffer{}, "", 0), commitReader{commitManyBills(1)}))
	tests := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"next": "mkr secret"}, commitBadNext},
		{map[string]any{"next": 5}, commitBadNext},
		{map[string]any{"mkr": "x"}, commitArgs},
	}
	for _, tt := range tests {
		if text, failed := commitCall(t, cs, tt.args); !failed || text != tt.want {
			t.Errorf("%v: failed %v, %q; want %q", tt.args, failed, text, tt.want)
		}
	}
}

func TestMCPCommitmentsFailsWithFixedText(t *testing.T) {
	logs := &lockedBuffer{}
	reader := fakeReader{err: errors.New("mkrsecret")}
	cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(logs, "", 0), reader))
	if text, failed := commitCall(t, cs, nil); !failed || text != textInternalError {
		t.Errorf("failed %v, %q; want the fixed internal error", failed, text)
	}
	if strings.Contains(logs.String(), "mkrsecret") {
		t.Errorf("log carries the reader's error: %q", logs.String())
	}
}

// A card with no label must not be named from the bill, and an unknown total is never zero.
func TestMCPCommitmentsUnlabelledCardAndUnknownTotal(t *testing.T) {
	data := commitManyBills(1)
	data.AccountLabels = nil
	data.Summary.Bills[0].TotalCents = nil
	_, rows := buildCommitments(*data)
	text, err := pageRows(nil, header{}, rows, "")
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	want := `{"sections":[{"name":"card_bills","rows":[{"card":null,"due_date":"bill-00000","status":"closed","total":null,"total_unknown":true}]}]}`
	if text != want {
		t.Errorf("result = %s\nwant %s", text, want)
	}
}

// Each figure the result can return is made negative on its own.
func TestMCPCommitmentsNegativeNote(t *testing.T) {
	minus, plus := int64(-1), int64(1)
	month := func(categories ...int64) models.CashflowCommittedMonth {
		m := models.CashflowCommittedMonth{Month: "2027-01"}
		for i, c := range categories {
			m.Cents += c
			m.Rows = append(m.Rows, models.CashflowCommittedRow{Category: fmt.Sprint(i), Cents: c})
		}
		return m
	}
	due, offset := month(-1, 5), month(-1, 5)
	tests := []struct {
		name     string
		summary  models.CashflowSummary
		negative bool
	}{
		{"nothing negative", models.CashflowSummary{Bills: []models.CashflowBill{{TotalCents: &plus}, {}}}, false},
		{"a bill", models.CashflowSummary{Bills: []models.CashflowBill{{TotalCents: &minus}}}, true},
		{"a category due now", models.CashflowSummary{Committed: models.CashflowCommitted{DueNow: &due}}, true},
		{"a later category", models.CashflowSummary{Committed: models.CashflowCommitted{Months: []models.CashflowCommittedMonth{offset}}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			head, _ := buildCommitments(models.Cashflow{Summary: tt.summary})
			if got := slices.Contains(head.Notes, noteNegativeCategory); got != tt.negative {
				t.Errorf("negative note = %v, want %v", got, tt.negative)
			}
		})
	}
}

// Without these an agent can add bills to installments or read an unknown total as nothing.
func TestMCPCommitmentsDescriptionExplainsFields(t *testing.T) {
	for _, want := range []string{
		"never add bills to due_now or future_months",
		"does not mean it is zero",
		"The only argument is next, with no default",
		"pass it back to get the following rows",
		"null means unknown",
	} {
		if !strings.Contains(descCommitments, want) {
			t.Errorf("description lacks %q", want)
		}
	}
}
