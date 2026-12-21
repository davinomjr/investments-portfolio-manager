package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Fake data only. Descriptions come from testfixture.Description through flowTwoRaw.

const (
	stabAccount        = "acc-stab"
	stabA              = "tx-stab-a"
	stabB              = "tx-stab-b"
	stabC              = "tx-stab-c"
	stabD              = "tx-stab-d"
	stabE              = "tx-stab-e"
	stabF              = "tx-stab-f"
	stabClock          = "2026-12-18T12:00:00Z"
	stabPosted         = "2026-12-15T15:00:00.000Z"
	stabPending        = "2026-12-16T15:00:00.000Z"
	stabLater          = "2026-12-16T17:00:00.000Z"
	stabClearHistSQL   = `UPDATE accounts SET history_complete_at = NULL WHERE id = ?`
	stabSetSourceSQL   = `UPDATE transactions SET source_class = ? WHERE id = ?`
	stabOverrideCount  = 3
	stabChangedAmount  = -11
	stabBeforeAmount   = -10
	stabFieldSeparator = "|"
)

// stabRawCols are the transaction columns the sync can rewrite; the first seven are the
// Pluggy-served fields, the last two are classification inputs the sync must keep.
var stabRawCols = []string{
	"account_id", "date", "amount", "amount_account_currency", "type", "status",
	"pluggy_category_id", "source_class", "own_transfer",
}

var stabRawSQL = func() string {
	cols := make([]string, 0, len(stabRawCols))
	for _, c := range stabRawCols {
		cols = append(cols, fmt.Sprintf("COALESCE(CAST(%s AS TEXT), '')", c))
	}
	return "SELECT " + strings.Join(cols, ", ") + " FROM transactions WHERE id = ?"
}()

const stabServedCols = 7

type stabEntry struct {
	served, full, out string
	res               cashflowResult
}

func stabPtr[T any](p *T) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprint(*p)
}

// stabRender lists every classifier input plus the result, so a change in any of them shows.
func stabRender(c cashflowClassified) string {
	r := c.Input.Row
	ov := "none"
	if o := c.Input.Override; o != nil {
		ov = fmt.Sprintf("%s|%s|%s|%s", o.Category, stabPtr(o.MonthOffset), stabPtr(o.Kind), stabPtr(o.Reviewed))
	}
	return strings.Join([]string{
		r.ID, r.AccountID, r.Date, r.Description, r.Type, r.Status, r.PluggyCategoryID, r.SourceClass,
		fmt.Sprintf("%v", r.Amount), stabPtr(r.AmountAccountCurrency), fmt.Sprintf("%t", r.OwnTransfer),
		r.BillID, stabPtr(r.InstallmentNumber), stabPtr(r.TotalInstallments),
		c.Input.AccountType, c.Input.Today, ov, fmt.Sprintf("%#v", c.Result),
	}, stabFieldSeparator)
}

func stabRawTuple(t *testing.T, svc *Service, id string) (served, full string) {
	t.Helper()
	cols := make([]string, len(stabRawCols))
	dest := make([]any, len(cols))
	for i := range cols {
		dest[i] = &cols[i]
	}
	err := svc.DB.QueryRowContext(context.Background(), stabRawSQL, id).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("raw row %s missing", id)
	}
	if err != nil {
		t.Fatalf("scan raw tuple %s: %v", id, err)
	}
	return strings.Join(cols[:stabServedCols], stabFieldSeparator), strings.Join(cols, stabFieldSeparator)
}

// stabSnapshot loads and classifies the scope twice over the same data and fails if the
// two runs differ, which is the purity check.
func stabSnapshot(t *testing.T, svc *Service) map[string]stabEntry {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("load cashflow: %v", err)
	}
	first := data.classifyAll()
	second := data.classifyAll()
	if len(first) != len(second) {
		t.Fatalf("classifier not pure: %d rows then %d rows", len(first), len(second))
	}
	out := make(map[string]stabEntry, len(first))
	for i, c := range first {
		if stabRender(c) != stabRender(second[i]) {
			t.Fatalf("classifier not pure for %s:\nfirst:  %s\nsecond: %s", c.Input.Row.ID, stabRender(c), stabRender(second[i]))
		}
		served, full := stabRawTuple(t, svc, c.Input.Row.ID)
		out[c.Input.Row.ID] = stabEntry{served: served, full: full, out: stabRender(c), res: c.Result}
	}
	return out
}

func TestStabilityAcrossSyncSequence(t *testing.T) {
	var body atomic.Value
	body.Store(`{"results":[],"next":null}`)
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, body.Load().(string)
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	clock, err := time.Parse(time.RFC3339, stabClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	txWindowClock(svc, clock)
	seedTxWindowAccount(t, svc, stabAccount, nil)
	spendID := cashflowWriteClassID(t, svc, classSpending)
	exchangeID := cashflowWriteClassID(t, svc, classExchange)
	spend := cashflowWriteSpendingName(t, svc)
	ctx := context.Background()

	state := map[string]string{
		stabA: flowTwoRaw(t, stabA, stabPosted, "alpha", stabBeforeAmount, txStatusPosted, spendID),
		stabB: flowTwoRaw(t, stabB, stabPending, "bravo", -20, txStatusPending, ""),
		stabC: flowTwoRaw(t, stabC, stabLater, "charlie", -40, txStatusPosted, exchangeID),
		stabD: flowTwoRaw(t, stabD, stabLater, "delta", -50, txStatusPosted, spendID),
		stabE: flowTwoRaw(t, stabE, stabLater, "echo", -60, txStatusPosted, ""),
		stabF: flowTwoRaw(t, stabF, stabLater, "foxtrot", -70, txStatusPosted, spendID),
	}
	serve := func(order ...string) []string {
		rows := make([]string, 0, len(order))
		for _, id := range order {
			rows = append(rows, state[id])
		}
		return rows
	}
	sync := func(runAt string, rows ...string) (pluggyTxSyncResult, error) {
		body.Store(fmt.Sprintf(`{"results":[%s],"next":null}`, strings.Join(rows, ",")))
		return svc.syncPluggyAccountTransactions(ctx, srv.Client(), "k", stabAccount, nil, runAt)
	}

	seed, err := sync(surviveRunStamps[0], serve(stabA, stabB, stabC, stabD, stabE)...)
	if err != nil {
		t.Fatalf("seed sync: %v", err)
	}
	if !seed.FullHistory {
		t.Fatalf("seed sync was not a full fetch")
	}
	if _, err := svc.DB.ExecContext(ctx, stabSetSourceSQL, classExchange, stabC); err != nil {
		t.Fatalf("set source_class: %v", err)
	}
	patch := func(id, body string) {
		t.Helper()
		if _, err := svc.PatchCashflowOverride(ctx, id, cashflowWriteParse(t, body)); err != nil {
			t.Fatalf("patch %s %s: %v", id, body, err)
		}
	}
	patch(stabB, `{"month_offset":1}`)
	patch(stabD, fmt.Sprintf(`{"kind":%q,"category":%q}`, kindSpending, spend))
	patch(stabE, `{"reviewed":true}`)

	baseline := surviveOverrideSnapshot(t, svc)
	if n := strings.Count(baseline, "\n") + 1; n != stabOverrideCount {
		t.Fatalf("override rows=%d, want %d\n%s", n, stabOverrideCount, baseline)
	}

	ids := []string{stabA, stabB, stabC, stabD, stabE, stabF}
	before := stabSnapshot(t, svc)

	type stabStep struct {
		name    string
		run     int
		clear   bool
		changeA bool
		order   []string
	}
	steps := []stabStep{
		{name: "reversed page order with a new row", run: 1, order: []string{stabF, stabE, stabD, stabC, stabB, stabA}},
		{name: "amount and pluggy category change on one row", run: 2, changeA: true, order: []string{stabA, stabB, stabC, stabD, stabE, stabF}},
		{name: "full refetch after history cleared, reversed", run: 3, clear: true, order: []string{stabF, stabE, stabD, stabC, stabB, stabA}},
	}

	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			if s.changeA {
				state[stabA] = flowTwoRaw(t, stabA, stabPosted, "alpha", stabChangedAmount, txStatusPosted, exchangeID)
			}
			if s.clear {
				if _, err := svc.DB.ExecContext(ctx, stabClearHistSQL, stabAccount); err != nil {
					t.Fatalf("clear history_complete_at: %v", err)
				}
			}
			result, err := sync(surviveRunStamps[s.run], serve(s.order...)...)
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if result.FullHistory != s.clear {
				t.Errorf("FullHistory=%v, want %v", result.FullHistory, s.clear)
			}
			if got := surviveOverrideSnapshot(t, svc); got != baseline {
				t.Errorf("override rows changed after sync\nwant:\n%s\ngot:\n%s", baseline, got)
			}

			after := stabSnapshot(t, svc)
			for _, id := range ids {
				b, hadBefore := before[id]
				a, hasAfter := after[id]
				if !hasAfter {
					if hadBefore {
						t.Errorf("row %s left the scope", id)
					}
					continue
				}
				if !hadBefore {
					if id != stabF {
						t.Errorf("row %s appeared in scope, only %s is added", id, stabF)
					}
					continue
				}
				if b.served == a.served {
					if b.full != a.full {
						t.Errorf("raw tuple of unchanged row %s changed\nbefore: %s\nafter:  %s", id, b.full, a.full)
					}
					if b.out != a.out {
						t.Errorf("classification of unchanged row %s changed\nbefore: %s\nafter:  %s", id, b.out, a.out)
					}
					continue
				}
				if id != stabA {
					t.Errorf("row %s raw changed, only %s changes in this sequence\nbefore: %s\nafter:  %s", id, stabA, b.served, a.served)
					continue
				}
				if a.res != stabChangedAResult {
					t.Errorf("changed row %s result\nwant: %#v\ngot:  %#v", id, stabChangedAResult, a.res)
				}
				if a.res.Sub != b.res.Sub || a.res.EffectiveMonth != b.res.EffectiveMonth || a.res.EffectiveDate != b.res.EffectiveDate {
					t.Errorf("changed row %s moved month or date\nbefore: %#v\nafter:  %#v", id, b.res, a.res)
				}
			}
			before = after
		})
	}
}

// stabChangedAResult is the hand-written output for stabA after it moves from spending at -10
// to the exchange class at -11: the row leaves spending and waits in the exchange review.
var stabChangedAResult = cashflowResult{
	Bucket:         bucketNotCounted,
	Category:       categoryUncategorized,
	ReviewReason:   reasonExchange,
	EffectiveMonth: "2026-12",
	EffectiveDate:  "2026-12-15",
	Cents:          -1100,
}
