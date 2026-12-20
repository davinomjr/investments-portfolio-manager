package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Overrides must stay identical in every column across every sync path.
// Descriptions are fake and come only from testfixture.Description.

const (
	survivePostedID      = "tx-survive-posted"
	survivePendingID     = "tx-survive-pending"
	survivePendingFullID = "tx-survive-pending-full"
	surviveAccountID     = "acc-survive"
	surviveClock         = "2026-12-18T12:00:00Z"
)

var surviveRunStamps = []string{
	"2026-12-18T12:00:00Z",
	"2026-12-18T12:01:00Z",
	"2026-12-18T12:02:00Z",
	"2026-12-18T12:03:00Z",
	"2026-12-18T12:04:00Z",
	"2026-12-18T12:05:00Z",
}

// surviveRaw builds one Pluggy transaction; the description is always a fake from testfixture.
func surviveRaw(t *testing.T, id, date, description string, amount float64, status string) string {
	t.Helper()
	payload := map[string]any{
		"id":             id,
		"date":           date,
		"description":    testfixture.Description(description),
		"descriptionRaw": testfixture.Description(description),
		"amount":         amount,
		"currencyCode":   "BRL",
		"type":           "DEBIT",
		"status":         status,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal fake transaction %s: %v", id, err)
	}
	return string(raw)
}

// surviveOverrideSnapshot renders every column of every override row, NULLs included.
func surviveOverrideSnapshot(t *testing.T, svc *Service) string {
	t.Helper()
	rows, err := svc.DB.QueryContext(context.Background(), `SELECT * FROM transaction_overrides ORDER BY transaction_id`)
	if err != nil {
		t.Fatalf("select transaction_overrides: %v", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	var lines []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan transaction_overrides: %v", err)
		}
		parts := make([]string, len(cols))
		for i, col := range cols {
			parts[i] = fmt.Sprintf("%s=%#v", col, vals[i])
		}
		lines = append(lines, strings.Join(parts, " "))
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate transaction_overrides: %v", err)
	}
	return strings.Join(lines, "\n")
}

func surviveSeedOverrides(t *testing.T, svc *Service) {
	t.Helper()
	ctx := context.Background()
	const stamp = "2026-12-01T00:00:00Z"
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed) VALUES(?, 'food', ?, 2, 'expense', 1)`, survivePostedID, stamp); err != nil {
		t.Fatalf("seed posted override: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset) VALUES('tx-survive-month-only', '', ?, -1)`, stamp); err != nil {
		t.Fatalf("seed month-only override: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed) VALUES(?, 'travel', ?, 0, 'income', 0)`, survivePendingID, stamp); err != nil {
		t.Fatalf("seed pending override: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed) VALUES(?, 'utilities', ?, 1, 'expense', 1)`, survivePendingFullID, stamp); err != nil {
		t.Fatalf("seed full-refetch pending override: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES('tx-survive-missing', 'rent', ?)`, stamp); err != nil {
		t.Fatalf("seed missing override: %v", err)
	}
}

func surviveStored(t *testing.T, svc *Service, id string) (description string, amount float64, exists bool) {
	t.Helper()
	err := svc.DB.QueryRowContext(context.Background(), `SELECT description, amount FROM transactions WHERE id = ?`, id).Scan(&description, &amount)
	if err == sql.ErrNoRows {
		return "", 0, false
	}
	if err != nil {
		t.Fatalf("load transaction %s: %v", id, err)
	}
	return description, amount, true
}

func TestOverridesSurviveEverySyncPath(t *testing.T) {
	var body atomic.Value
	body.Store(`{"results":[],"next":null}`)
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, body.Load().(string)
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	clock, err := time.Parse(time.RFC3339, surviveClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	txWindowClock(svc, clock)
	seedTxWindowAccount(t, svc, surviveAccountID, nil)
	surviveSeedOverrides(t, svc)

	baseline := surviveOverrideSnapshot(t, svc)
	if n := strings.Count(baseline, "\n") + 1; n != 5 {
		t.Fatalf("seeded override rows=%d, want 5\n%s", n, baseline)
	}

	type step struct {
		name        string
		clearHist   bool
		respond     string
		wantFull    bool
		wantDate    string
		wantDelete  int
		wantDesc    string
		wantAmount  float64
		wantPend    bool
		wantPendD   string
		wantPendFul bool
	}
	steps := []step{
		{
			name:        "first full fetch upserts",
			respond:     surviveRaw(t, survivePostedID, "2026-12-15T15:00:00.000Z", "alpha", -10, "POSTED") + "," + surviveRaw(t, survivePendingID, "2026-12-16T15:00:00.000Z", "bravo", -20, "PENDING") + "," + surviveRaw(t, survivePendingFullID, "2026-12-16T16:00:00.000Z", "hotel", -30, "PENDING"),
			wantFull:    true,
			wantDate:    "",
			wantDelete:  0,
			wantDesc:    testfixture.Description("alpha"),
			wantAmount:  -10,
			wantPend:    true,
			wantPendD:   testfixture.Description("bravo"),
			wantPendFul: true,
		},
		{
			name:        "second run is a windowed fetch",
			respond:     surviveRaw(t, survivePostedID, "2026-12-15T15:00:00.000Z", "charlie", -11, "POSTED") + "," + surviveRaw(t, survivePendingID, "2026-12-16T15:00:00.000Z", "bravo", -20, "PENDING") + "," + surviveRaw(t, survivePendingFullID, "2026-12-16T16:00:00.000Z", "hotel", -30, "PENDING"),
			wantFull:    false,
			wantDate:    "2026-10-19",
			wantDelete:  0,
			wantDesc:    testfixture.Description("charlie"),
			wantAmount:  -11,
			wantPend:    true,
			wantPendD:   testfixture.Description("bravo"),
			wantPendFul: true,
		},
		{
			name:        "rerun with changed amounts and descriptions",
			respond:     surviveRaw(t, survivePostedID, "2026-12-15T15:00:00.000Z", "delta", -12, "POSTED") + "," + surviveRaw(t, survivePendingID, "2026-12-16T15:00:00.000Z", "echo", -21, "PENDING") + "," + surviveRaw(t, survivePendingFullID, "2026-12-16T16:00:00.000Z", "india", -31, "PENDING"),
			wantFull:    false,
			wantDate:    "2026-10-19",
			wantDelete:  0,
			wantDesc:    testfixture.Description("delta"),
			wantAmount:  -12,
			wantPend:    true,
			wantPendD:   testfixture.Description("echo"),
			wantPendFul: true,
		},
		{
			name:       "full refetch after history was cleared drops one pending row",
			clearHist:  true,
			respond:    surviveRaw(t, survivePostedID, "2026-12-15T15:00:00.000Z", "foxtrot", -13, "POSTED") + "," + surviveRaw(t, survivePendingID, "2026-12-16T15:00:00.000Z", "golf", -22, "PENDING"),
			wantFull:   true,
			wantDate:   "",
			wantDelete: 1,
			wantDesc:   testfixture.Description("foxtrot"),
			wantAmount: -13,
			wantPend:   true,
			wantPendD:  testfixture.Description("golf"),
		},
		{
			name:       "windowed run where the remaining pending row is no longer returned",
			respond:    surviveRaw(t, survivePostedID, "2026-12-15T15:00:00.000Z", "hotel", -14, "POSTED"),
			wantFull:   false,
			wantDate:   "2026-10-19",
			wantDelete: 1,
			wantDesc:   testfixture.Description("hotel"),
			wantAmount: -14,
			wantPend:   false,
		},
	}

	for i, s := range steps {
		ok := t.Run(s.name, func(t *testing.T) {
			if s.clearHist {
				if _, err := svc.DB.ExecContext(context.Background(), `UPDATE accounts SET history_complete_at = NULL WHERE id = ?`, surviveAccountID); err != nil {
					t.Fatalf("clear history_complete_at: %v", err)
				}
			}
			body.Store(fmt.Sprintf(`{"results":[%s],"next":null}`, s.respond))

			result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", surviveAccountID, nil, surviveRunStamps[i])
			if err != nil {
				t.Fatalf("syncPluggyAccountTransactions: %v", err)
			}
			if result.FullHistory != s.wantFull {
				t.Errorf("FullHistory=%v, want %v", result.FullHistory, s.wantFull)
			}
			if result.DateFrom != s.wantDate {
				t.Errorf("DateFrom=%q, want %q", result.DateFrom, s.wantDate)
			}
			if result.Deleted != s.wantDelete {
				t.Errorf("Deleted=%d, want %d", result.Deleted, s.wantDelete)
			}

			// The POSTED row must really have been upserted by this run.
			desc, amount, exists := surviveStored(t, svc, survivePostedID)
			if !exists {
				t.Fatalf("posted transaction %s missing after sync", survivePostedID)
			}
			if desc != s.wantDesc || amount != s.wantAmount {
				t.Errorf("posted row description=%q amount=%v, want %q amount=%v", desc, amount, s.wantDesc, s.wantAmount)
			}

			// A PENDING row exists only while it is still returned.
			pendDesc, _, pendExists := surviveStored(t, svc, survivePendingID)
			if pendExists != s.wantPend {
				t.Errorf("pending transaction exists=%v, want %v", pendExists, s.wantPend)
			}
			if pendExists && pendDesc != s.wantPendD {
				t.Errorf("pending row description=%q, want %q", pendDesc, s.wantPendD)
			}
			_, _, fullExists := surviveStored(t, svc, survivePendingFullID)
			if fullExists != s.wantPendFul {
				t.Errorf("full-refetch pending transaction exists=%v, want %v", fullExists, s.wantPendFul)
			}

			if got := surviveOverrideSnapshot(t, svc); got != baseline {
				t.Errorf("transaction_overrides changed after sync\nwant:\n%s\ngot:\n%s", baseline, got)
			}
		})
		if !ok {
			break
		}
	}
}
