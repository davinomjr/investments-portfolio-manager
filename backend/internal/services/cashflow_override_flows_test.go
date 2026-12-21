package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	flowOneBankID   = "flow-one-bank"
	flowOneTransfer = "tx-flow-one-transfer"
	flowOneExchange = "tx-flow-one-exchange"
	flowOneSpend    = "tx-flow-one-spend"
	flowOneLimit    = 100
)

var flowOneToday = time.Date(2026, time.December, 15, 12, 0, 0, 0, snapshotLocation)

type flowOneReview struct {
	total    int
	byReason map[string]int
}

func flowOneSetup(t *testing.T) (*Service, string) {
	t.Helper()
	svc := cashflowLoadService(t, []string{cashflowWriteItem}, []string{cashflowWriteMarker})
	svc.now = func() time.Time { return flowOneToday }
	cashflowLoadAccount(t, svc, flowOneBankID, cashflowWriteItem, accountTypeBank, "", nil, nil)
	cashflowLoadTx(t, svc, testfixture.Row{ID: flowOneTransfer, AccountID: flowOneBankID, Date: "2026-12-10", Description: testfixture.Description("transfer"), Amount: -100, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: cashflowWriteClassID(t, svc, classGenericTransfer)}, "")
	cashflowLoadTx(t, svc, testfixture.Row{ID: flowOneExchange, AccountID: flowOneBankID, Date: "2026-12-11", Description: testfixture.Description("exchange"), Amount: -20, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: cashflowWriteClassID(t, svc, classExchange)}, "")
	cashflowLoadTx(t, svc, testfixture.Row{ID: flowOneSpend, AccountID: flowOneBankID, Date: "2026-12-12", Description: testfixture.Description("spend"), Amount: -50, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: cashflowWriteClassID(t, svc, classSpending)}, "")
	return svc, cashflowWriteSpendingName(t, svc)
}

func flowOneQueue(t *testing.T, svc *Service) flowOneReview {
	t.Helper()
	sum, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	page, err := svc.CashflowReview(context.Background(), "", 1, flowOneLimit)
	if err != nil {
		t.Fatalf("review queue: %v", err)
	}
	if sum.Review.Total != page.Total {
		t.Fatalf("summary review total=%d, queue total=%d", sum.Review.Total, page.Total)
	}
	return flowOneReview{total: sum.Review.Total, byReason: sum.Review.ByReason}
}

func flowOneWant(t *testing.T, svc *Service, total, bank int) {
	t.Helper()
	got := flowOneQueue(t, svc)
	if got.total != total || got.byReason[reasonBankTransfers] != bank {
		t.Fatalf("queue total=%d bank_transfers=%d, want total=%d bank_transfers=%d", got.total, got.byReason[reasonBankTransfers], total, bank)
	}
	var sumReasons int
	for _, n := range got.byReason {
		sumReasons += n
	}
	if sumReasons > got.total {
		t.Fatalf("by_reason sums to %d, above total %d", sumReasons, got.total)
	}
}

// flowOneWithoutReview renders the summary with the review block zeroed, so any change to money
// or categories shows up and queue changes do not.
func flowOneWithoutReview(t *testing.T, svc *Service) string {
	t.Helper()
	sum, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	sum.Review = models.CashflowReview{}
	raw, err := json.Marshal(sum)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	return string(raw)
}

func flowOneBucket(t *testing.T, svc *Service, id string) cashflowBucket {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("load cashflow: %v", err)
	}
	in, ok := cashflowFindInput(data, id)
	if !ok {
		t.Fatalf("transaction %s not in scope", id)
	}
	return classifyCashflow(in).Bucket
}

func flowOnePatch(t *testing.T, svc *Service, id, body string) {
	t.Helper()
	if _, err := svc.PatchCashflowOverride(context.Background(), id, cashflowWriteParse(t, body)); err != nil {
		t.Fatalf("patch %s %s: %v", id, body, err)
	}
}

func TestFlowUnReviewReturnsRowToQueue(t *testing.T) {
	t.Run("category implies reviewed and leaves the queue", func(t *testing.T) {
		svc, spend := flowOneSetup(t)
		flowOneWant(t, svc, 2, 1)
		flowOnePatch(t, svc, flowOneTransfer, fmt.Sprintf(`{"category":%q}`, spend))
		flowOneWant(t, svc, 1, 0)
	})
	for _, body := range []string{`{"reviewed":false}`, `{"reviewed":null}`} {
		t.Run("un-review returns to bank_transfers "+body, func(t *testing.T) {
			svc, spend := flowOneSetup(t)
			flowOnePatch(t, svc, flowOneTransfer, fmt.Sprintf(`{"category":%q}`, spend))
			flowOneWant(t, svc, 1, 0)
			flowOnePatch(t, svc, flowOneTransfer, body)
			flowOneWant(t, svc, 2, 1)
		})
	}
	t.Run("explicit reviewed true removes the row without changing numbers", func(t *testing.T) {
		svc, _ := flowOneSetup(t)
		before := flowOneWithoutReview(t, svc)
		flowOnePatch(t, svc, flowOneTransfer, `{"reviewed":true}`)
		flowOneWant(t, svc, 1, 0)
		if after := flowOneWithoutReview(t, svc); after != before {
			t.Fatalf("summary changed on reviewed-only write\nbefore: %s\nafter:  %s", before, after)
		}
	})
	t.Run("exchange row resolved to spending leaves the queue and enters spending", func(t *testing.T) {
		svc, spend := flowOneSetup(t)
		if got := flowOneBucket(t, svc, flowOneExchange); got == bucketSpending {
			t.Fatalf("exchange row starts in spending")
		}
		before := flowOneWithoutReview(t, svc)
		flowOnePatch(t, svc, flowOneExchange, fmt.Sprintf(`{"kind":%q,"category":%q}`, kindSpending, spend))
		flowOneWant(t, svc, 1, 1)
		if got := flowOneBucket(t, svc, flowOneExchange); got != bucketSpending {
			t.Fatalf("resolved exchange bucket=%q, want %q", got, bucketSpending)
		}
		if flowOneWithoutReview(t, svc) == before {
			t.Fatalf("summary unchanged after moving exchange cents into spending")
		}
	})
	t.Run("clearing kind and category puts the exchange row back", func(t *testing.T) {
		svc, spend := flowOneSetup(t)
		flowOnePatch(t, svc, flowOneExchange, fmt.Sprintf(`{"kind":%q,"category":%q}`, kindSpending, spend))
		flowOnePatch(t, svc, flowOneExchange, `{"kind":null,"category":null}`)
		flowOneWant(t, svc, 2, 1)
		if got := flowOneBucket(t, svc, flowOneExchange); got == bucketSpending {
			t.Fatalf("cleared exchange row still in spending")
		}
	})
}

// Flow 2 uses its own raw payload so the exchange row maps to the exchange class through the sync.

const (
	flowTwoAccount = "acc-flow-two"
	flowTwoA       = "tx-flow-two-a"
	flowTwoB       = "tx-flow-two-b"
	flowTwoC       = "tx-flow-two-c"
	flowTwoD       = "tx-flow-two-d"
	flowTwoE       = "tx-flow-two-e"
	flowTwoClock   = "2026-12-18T12:00:00Z"
	flowTwoRawSQL  = `SELECT date, amount, description, status FROM transactions WHERE id = ?`
)

func flowTwoRaw(t *testing.T, id, date, description string, amount float64, status, categoryID string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"id":             id,
		"date":           date,
		"description":    testfixture.Description(description),
		"descriptionRaw": testfixture.Description(description),
		"amount":         amount,
		"currencyCode":   "BRL",
		"type":           "DEBIT",
		"status":         status,
		"categoryId":     categoryID,
	})
	if err != nil {
		t.Fatalf("marshal fake transaction %s: %v", id, err)
	}
	return string(raw)
}

type flowTwoStep struct {
	name     string
	clear    bool
	rows     []string
	wantFull bool
	wantB    bool
	wantC    bool
	wantDel  int
}

func flowTwoRawTuples(t *testing.T, svc *Service) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, id := range []string{flowTwoA, flowTwoB, flowTwoC, flowTwoD, flowTwoE} {
		var date, desc, status string
		var amount float64
		err := svc.DB.QueryRowContext(context.Background(), flowTwoRawSQL, id).Scan(&date, &amount, &desc, &status)
		if err != nil {
			continue
		}
		out[id] = fmt.Sprintf("%s|%v|%s|%s", date, amount, desc, status)
	}
	return out
}

func flowTwoClassification(t *testing.T, svc *Service) map[string]string {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("load cashflow: %v", err)
	}
	out := map[string]string{}
	for _, c := range data.classifyAll() {
		out[c.Input.Row.ID] = fmt.Sprintf("%#v", c.Result)
	}
	return out
}

func TestFlowOverridesSurviveSyncSequence(t *testing.T) {
	var body atomic.Value
	body.Store(`{"results":[],"next":null}`)
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, body.Load().(string)
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	clock, err := time.Parse(time.RFC3339, flowTwoClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	txWindowClock(svc, clock)
	seedTxWindowAccount(t, svc, flowTwoAccount, nil)
	spend := cashflowWriteSpendingName(t, svc)
	spendID := cashflowWriteClassID(t, svc, classSpending)
	exchangeID := cashflowWriteClassID(t, svc, classExchange)
	ctx := context.Background()

	sync := func(runAt string, rows ...string) (pluggyTxSyncResult, error) {
		body.Store(fmt.Sprintf(`{"results":[%s],"next":null}`, strings.Join(rows, ",")))
		return svc.syncPluggyAccountTransactions(ctx, srv.Client(), "k", flowTwoAccount, nil, runAt)
	}
	seed, err := sync("2026-12-18T12:00:00Z",
		flowTwoRaw(t, flowTwoA, "2026-12-15T15:00:00.000Z", "alpha", -10, "POSTED", spendID),
		flowTwoRaw(t, flowTwoB, "2026-12-16T15:00:00.000Z", "bravo", -20, "PENDING", ""),
		flowTwoRaw(t, flowTwoC, "2026-12-16T16:00:00.000Z", "charlie", -30, "PENDING", ""),
		flowTwoRaw(t, flowTwoD, "2026-12-16T17:00:00.000Z", "delta", -40, "POSTED", exchangeID),
		flowTwoRaw(t, flowTwoE, "2026-12-16T18:00:00.000Z", "echo", -50, "POSTED", ""),
	)
	if err != nil {
		t.Fatalf("seed sync: %v", err)
	}
	if !seed.FullHistory {
		t.Fatalf("seed sync was not a full fetch")
	}

	flowTwoPatch := func(id, b string) {
		t.Helper()
		if _, err := svc.PatchCashflowOverride(ctx, id, cashflowWriteParse(t, b)); err != nil {
			t.Fatalf("patch %s %s: %v", id, b, err)
		}
	}
	flowTwoPatch(flowTwoA, fmt.Sprintf(`{"category":%q}`, spend))
	flowTwoPatch(flowTwoB, `{"month_offset":1}`)
	flowTwoPatch(flowTwoC, fmt.Sprintf(`{"kind":%q}`, kindMove))
	flowTwoPatch(flowTwoD, fmt.Sprintf(`{"kind":%q,"category":%q}`, kindSpending, spend))
	flowTwoPatch(flowTwoE, `{"reviewed":true}`)

	baseline := surviveOverrideSnapshot(t, svc)
	if n := strings.Count(baseline, "\n") + 1; n != 5 {
		t.Fatalf("override rows=%d, want 5\n%s", n, baseline)
	}

	steps := []flowTwoStep{
		{
			name:     "windowed rerun with a changed posted description",
			rows:     []string{flowTwoRaw(t, flowTwoA, "2026-12-15T15:00:00.000Z", "foxtrot", -11, "POSTED", spendID), flowTwoRaw(t, flowTwoB, "2026-12-16T15:00:00.000Z", "bravo", -20, "PENDING", ""), flowTwoRaw(t, flowTwoC, "2026-12-16T16:00:00.000Z", "charlie", -30, "PENDING", ""), flowTwoRaw(t, flowTwoD, "2026-12-16T17:00:00.000Z", "delta", -40, "POSTED", exchangeID), flowTwoRaw(t, flowTwoE, "2026-12-16T18:00:00.000Z", "echo", -50, "POSTED", "")},
			wantFull: false, wantB: true, wantC: true, wantDel: 0,
		},
		{
			name:     "full refetch after history cleared drops one pending row",
			clear:    true,
			rows:     []string{flowTwoRaw(t, flowTwoA, "2026-12-15T15:00:00.000Z", "golf", -12, "POSTED", spendID), flowTwoRaw(t, flowTwoB, "2026-12-16T15:00:00.000Z", "bravo", -20, "PENDING", ""), flowTwoRaw(t, flowTwoD, "2026-12-16T17:00:00.000Z", "delta", -40, "POSTED", exchangeID), flowTwoRaw(t, flowTwoE, "2026-12-16T18:00:00.000Z", "echo", -50, "POSTED", "")},
			wantFull: true, wantB: true, wantC: false, wantDel: 1,
		},
		{
			name:     "windowed run where the last pending row is no longer returned",
			rows:     []string{flowTwoRaw(t, flowTwoA, "2026-12-15T15:00:00.000Z", "hotel", -13, "POSTED", spendID), flowTwoRaw(t, flowTwoD, "2026-12-16T17:00:00.000Z", "delta", -40, "POSTED", exchangeID), flowTwoRaw(t, flowTwoE, "2026-12-16T18:00:00.000Z", "echo", -50, "POSTED", "")},
			wantFull: false, wantB: false, wantC: false, wantDel: 1,
		},
	}

	for i, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			if s.clear {
				if _, err := svc.DB.ExecContext(ctx, `UPDATE accounts SET history_complete_at = NULL WHERE id = ?`, flowTwoAccount); err != nil {
					t.Fatalf("clear history_complete_at: %v", err)
				}
			}
			rawsBefore := flowTwoRawTuples(t, svc)
			classBefore := flowTwoClassification(t, svc)

			result, err := sync(surviveRunStamps[i+1], s.rows...)
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if result.FullHistory != s.wantFull {
				t.Errorf("FullHistory=%v, want %v", result.FullHistory, s.wantFull)
			}
			if result.Deleted != s.wantDel {
				t.Errorf("Deleted=%d, want %d", result.Deleted, s.wantDel)
			}
			if _, _, exists := surviveStored(t, svc, flowTwoB); exists != s.wantB {
				t.Errorf("pending B exists=%v, want %v", exists, s.wantB)
			}
			if _, _, exists := surviveStored(t, svc, flowTwoC); exists != s.wantC {
				t.Errorf("pending C exists=%v, want %v", exists, s.wantC)
			}

			if got := surviveOverrideSnapshot(t, svc); got != baseline {
				t.Errorf("override rows changed after sync\nwant:\n%s\ngot:\n%s", baseline, got)
			}

			rawsAfter := flowTwoRawTuples(t, svc)
			classAfter := flowTwoClassification(t, svc)
			for id, tuple := range rawsBefore {
				after, still := rawsAfter[id]
				if !still || after != tuple {
					continue
				}
				if classAfter[id] != classBefore[id] {
					t.Errorf("classification of unchanged row %s changed\nbefore: %s\nafter:  %s", id, classBefore[id], classAfter[id])
				}
			}
		})
	}
}
