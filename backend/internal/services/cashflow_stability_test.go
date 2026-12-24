package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description; documents and ISPBs
// come from the shared fake constants used by the source tests.

const (
	stabBankAccount = "acc-stab-bank"
	stabCardAccount = "acc-stab-card"

	stabA = "tx-stab-a"
	stabB = "tx-stab-b"
	stabC = "tx-stab-c"
	stabD = "tx-stab-d"
	stabE = "tx-stab-e"
	stabF = "tx-stab-f"
	stabG = "tx-stab-card-purchase"
	stabH = "tx-stab-card-refund"

	stabClock   = "2026-12-18T12:00:00Z"
	stabPosted  = "2026-12-15T15:00:00.000Z"
	stabPending = "2026-12-16T15:00:00.000Z"
	stabLater   = "2026-12-16T17:00:00.000Z"

	stabDescA = "alpha"
	stabDescB = "bravo"
	stabDescC = "charlie"
	stabDescD = "delta"
	stabDescE = "echo"
	stabDescF = "foxtrot"
	stabDescG = "golf"
	stabDescH = "hotel"

	stabAmountA        = -10
	stabAmountAChanged = -11
	stabAmountB        = -20
	stabAmountC        = 500
	stabAmountD        = -40
	stabAmountE        = -60
	stabAmountF        = -70
	stabAmountG        = -80
	stabAmountH        = 30

	stabBillID       = "stab-bill-1"
	stabBillPostDate = "2026-12-20"
	stabInstallment  = 1
	stabInstallTotal = 3

	stabClearHistSQL = `UPDATE accounts SET history_complete_at = NULL WHERE id = ?`
	stabSetCardSQL   = `INSERT INTO accounts(id, item_id, type, synced_at) VALUES(?, 'item-1', 'CREDIT', '2026-12-01T00:00:00Z')`
	stabOverrideRows = 3
	stabSeparator    = "|"
)

// stabRawCols are the transaction columns the sync can rewrite. The first seven are the
// Pluggy-served fields; the rest are the description, bill and installment fields, plus the
// two classification inputs the sync must keep.
var stabRawCols = []string{
	"account_id", "date", "amount", "amount_account_currency", "type", "status",
	"pluggy_category_id", "description", "bill_id", "bill_post_date",
	"installment_number", "total_installments", "source_class", "own_transfer",
}

const stabServedCols = 7

var stabRawSQL = func() string {
	cols := make([]string, 0, len(stabRawCols))
	for _, c := range stabRawCols {
		cols = append(cols, fmt.Sprintf("COALESCE(CAST(%s AS TEXT), '')", c))
	}
	return "SELECT " + strings.Join(cols, ", ") + " FROM transactions WHERE id = ?"
}()

var stabSetSourceSQL = `UPDATE transactions SET source_class = ? WHERE id = ?`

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
	}, stabSeparator)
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
	return strings.Join(cols[:stabServedCols], stabSeparator), strings.Join(cols, stabSeparator)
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

// stabPayload builds one fake Pluggy transaction. paymentData and card are optional.
func stabPayload(t *testing.T, id, date, description string, amount float64, txType, status, categoryID string, paymentData, card map[string]any) string {
	t.Helper()
	payload := map[string]any{
		"id":             id,
		"date":           date,
		"description":    testfixture.Description(description),
		"descriptionRaw": testfixture.Description(description),
		"amount":         amount,
		"currencyCode":   "BRL",
		"type":           txType,
		"status":         status,
		"categoryId":     categoryID,
	}
	if paymentData != nil {
		payload["paymentData"] = paymentData
	}
	if card != nil {
		payload["creditCardMetadata"] = card
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal fake transaction %s: %v", id, err)
	}
	return string(raw)
}

func stabCard() map[string]any {
	return map[string]any{
		"purchaseDate":      stabPosted,
		"billPostDate":      stabBillPostDate,
		"billId":            stabBillID,
		"installmentNumber": stabInstallment,
		"totalInstallments": stabInstallTotal,
	}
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
	svc.Config.Cashflow = testSourceConfig()
	clock, err := time.Parse(time.RFC3339, stabClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	txWindowClock(svc, clock)
	seedTxWindowAccount(t, svc, stabBankAccount, nil)
	if _, err := svc.DB.ExecContext(context.Background(), stabSetCardSQL, stabCardAccount); err != nil {
		t.Fatalf("seed card account: %v", err)
	}
	spendID := cashflowWriteClassID(t, svc, classSpending)
	exchangeID := cashflowWriteClassID(t, svc, classExchange)
	spend := cashflowWriteSpendingName(t, svc)
	ctx := context.Background()

	own := testOwnSet
	ownDoc := testOwnCPF
	salaryParty := srcSyncParty("CPF", ownDoc, testSalaryISPB)
	connectedParty := srcSyncParty("CPF", ownDoc, testConnectedISPB)
	unlistedOwnParty := srcSyncParty("CPF", ownDoc, testUnlistedISPB)

	state := map[string]string{
		stabA: stabPayload(t, stabA, stabPosted, stabDescA, stabAmountA, txTypeDebit, txStatusPosted, spendID, nil, nil),
		stabB: stabPayload(t, stabB, stabPending, stabDescB, stabAmountB, txTypeDebit, txStatusPending, "", nil, nil),
		stabC: stabPayload(t, stabC, stabLater, stabDescC, stabAmountC, txTypeCredit, txStatusPosted, "",
			map[string]any{"paymentMethod": "PIX", "payer": salaryParty}, nil),
		stabD: stabPayload(t, stabD, stabLater, stabDescD, stabAmountD, txTypeDebit, txStatusPosted, spendID,
			map[string]any{"paymentMethod": "PIX", "receiver": connectedParty}, nil),
		stabE: stabPayload(t, stabE, stabLater, stabDescE, stabAmountE, txTypeDebit, txStatusPosted, "",
			map[string]any{"paymentMethod": "PIX", "payer": unlistedOwnParty, "receiver": unlistedOwnParty}, nil),
		stabF: stabPayload(t, stabF, stabLater, stabDescF, stabAmountF, txTypeDebit, txStatusPosted, spendID, nil, nil),
	}
	cardState := map[string]string{
		stabG: stabPayload(t, stabG, stabPosted, stabDescG, stabAmountG, txTypeDebit, txStatusPosted, spendID, nil, stabCard()),
		stabH: stabPayload(t, stabH, stabLater, stabDescH, stabAmountH, txTypeCredit, txStatusPosted, "", nil, stabCard()),
	}
	serve := func(from map[string]string, order ...string) []string {
		rows := make([]string, 0, len(order))
		for _, id := range order {
			rows = append(rows, from[id])
		}
		return rows
	}
	sync := func(runAt, accountID string, rows ...string) (pluggyTxSyncResult, error) {
		body.Store(fmt.Sprintf(`{"results":[%s],"next":null}`, strings.Join(rows, ",")))
		return svc.syncPluggyAccountTransactions(ctx, srv.Client(), "k", accountID, own, runAt)
	}
	// syncAll runs the bank sync, then the card sync, with one run stamp.
	syncAll := func(runAt string, bankOrder, cardOrder []string) (pluggyTxSyncResult, error) {
		result, err := sync(runAt, stabBankAccount, serve(state, bankOrder...)...)
		if err != nil {
			return result, err
		}
		_, err = sync(runAt, stabCardAccount, serve(cardState, cardOrder...)...)
		return result, err
	}

	seedBank := []string{stabA, stabB, stabC, stabD, stabE}
	seedCard := []string{stabG, stabH}
	seed, err := syncAll(surviveRunStamps[0], seedBank, seedCard)
	if err != nil {
		t.Fatalf("seed sync: %v", err)
	}
	if !seed.FullHistory {
		t.Fatalf("seed sync was not a full fetch")
	}
	if _, err := svc.DB.ExecContext(ctx, stabSetSourceSQL, sourceSalary, stabC); err != nil {
		t.Fatalf("seed source_class: %v", err)
	}
	patch := func(id, body string) {
		t.Helper()
		if _, err := svc.PatchCashflowOverride(ctx, id, cashflowWriteParse(t, body)); err != nil {
			t.Fatalf("patch %s %s: %v", id, body, err)
		}
	}
	patch(stabB, `{"month_offset":1}`)
	patch(stabD, fmt.Sprintf(`{"kind":%q,"category":%q}`, kindSpending, spend))
	patch(stabE, fmt.Sprintf(`{"kind":%q,"move_type":%q,"reviewed":true}`, kindMove, string(config.MoveOwnTransfer)))

	baseline := surviveOverrideSnapshot(t, svc)
	if n := strings.Count(baseline, "\n") + 1; n != stabOverrideRows {
		t.Fatalf("override rows=%d, want %d\n%s", n, stabOverrideRows, baseline)
	}

	before := stabSnapshot(t, svc)
	if got := before[stabC].res.Bucket; got != bucketIncome {
		t.Fatalf("salary row bucket=%q before the sequence, want %q", got, bucketIncome)
	}
	if !strings.Contains(before[stabD].full, stabSeparator+sourceOwnConnected+stabSeparator) {
		t.Fatalf("connected row was not derived as %s: %s", sourceOwnConnected, before[stabD].full)
	}
	if !strings.HasSuffix(before[stabE].full, stabSeparator+"1") {
		t.Fatalf("own-transfer row was not stored with own_transfer=1: %s", before[stabE].full)
	}

	type stabStep struct {
		name      string
		runIdx    int
		clear     bool
		changeA   bool
		keepCfg   bool
		wantFull  bool
		bankOrder []string
		cardOrder []string
	}
	forward := []string{stabA, stabB, stabC, stabD, stabE, stabF}
	reversed := []string{stabF, stabE, stabD, stabC, stabB, stabA}
	cardForward := []string{stabG, stabH}
	cardReversed := []string{stabH, stabG}
	steps := []stabStep{
		{name: "reversed page order with a new row", runIdx: 1, bankOrder: reversed, cardOrder: cardReversed},
		{name: "amount and pluggy category change on one row", runIdx: 2, changeA: true, bankOrder: forward, cardOrder: cardForward},
		{name: "source config incomplete keeps stored sources", runIdx: 3, keepCfg: true, bankOrder: forward, cardOrder: cardForward},
		{name: "full refetch after history cleared re-derives sources", runIdx: 4, clear: true, wantFull: true, bankOrder: reversed, cardOrder: cardReversed},
		{name: "identical re-run with identical page order", runIdx: 5, bankOrder: reversed, cardOrder: cardReversed},
	}

	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			if s.changeA {
				state[stabA] = stabPayload(t, stabA, stabPosted, stabDescA, stabAmountAChanged, txTypeDebit, txStatusPosted, exchangeID, nil, nil)
			}
			if s.clear {
				if _, err := svc.DB.ExecContext(ctx, stabClearHistSQL, stabBankAccount); err != nil {
					t.Fatalf("clear history_complete_at: %v", err)
				}
			}
			if s.keepCfg {
				svc.Config.Cashflow = config.CashflowConfig{}
				defer func() { svc.Config.Cashflow = testSourceConfig() }()
			}
			result, err := syncAll(surviveRunStamps[s.runIdx], s.bankOrder, s.cardOrder)
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if result.FullHistory != s.wantFull {
				t.Errorf("FullHistory=%v, want %v", result.FullHistory, s.wantFull)
			}
			if got := surviveOverrideSnapshot(t, svc); got != baseline {
				t.Errorf("override rows changed after sync\nwant:\n%s\ngot:\n%s", baseline, got)
			}

			after := stabSnapshot(t, svc)
			if got := after[stabC].res.Bucket; got != bucketIncome {
				t.Errorf("salary row bucket=%q after %s, want %q", got, s.name, bucketIncome)
			}
			for id := range before {
				if _, ok := after[id]; !ok {
					t.Errorf("row %s left the scope", id)
				}
			}
			for id, a := range after {
				b, hadBefore := before[id]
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
