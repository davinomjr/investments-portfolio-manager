package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/models"
)

func TestMCPPartialDataNotesOnEveryPage(t *testing.T) {
	failed := models.CashflowRulesImport{Failed: true}
	bills := make([]models.CashflowBill, 2000)
	for i := range bills {
		bills[i] = models.CashflowBill{AccountID: fmt.Sprintf("acc-%d", i), DueDate: "2026-12-10", Status: "open"}
	}
	list := models.TransactionList{RulesImport: failed}
	list.RateProvisional = true
	for range 2000 {
		list.Rows = append(list.Rows, txRow("2026-12-10", "fake description of a fake row", nil))
	}
	reader := txNewReader(list)
	reader.data = models.Cashflow{
		ProvisionalCommitments: true,
		Summary:                models.CashflowSummary{Bills: bills, RulesImport: failed},
	}
	for _, tool := range []string{toolCommitments, toolTransactions} {
		t.Run(tool, func(t *testing.T) {
			cs := connectTo(t, New(fixedClock(t, "2026-12-28T12:00:00Z"), log.New(&lockedBuffer{}, "", 0), reader))
			args, pages := map[string]any{}, 0
			for {
				text := provPage(t, cs, tool, args)
				var got struct {
					Notes []string `json:"notes"`
					Next  string   `json:"next"`
				}
				if err := json.Unmarshal([]byte(text), &got); err != nil {
					t.Fatalf("page %d: %v", pages, err)
				}
				pages++
				for _, want := range []string{noteProvisionalRate, noteRulesNotImported} {
					if !slices.Contains(got.Notes, want) {
						t.Errorf("page %d lacks %q", pages, want)
					}
				}
				if len(text) >= maxResultChars {
					t.Errorf("page %d has %d characters", pages, len(text))
				}
				if got.Next == "" {
					break
				}
				args[argNext] = got.Next
			}
			if pages < 2 {
				t.Errorf("pages = %d, want several", pages)
			}
		})
	}
}

func provPage(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	text := resultText(t, res)
	if res.IsError {
		t.Fatalf("result is an error: %s", text)
	}
	return text
}
