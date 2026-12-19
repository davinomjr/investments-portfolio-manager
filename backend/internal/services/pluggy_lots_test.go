package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// lotsFakePluggy serves a mutable /investments response so a test can resync
// with different investments.
type lotsFakePluggy struct {
	mu      sync.Mutex
	results []map[string]any
}

func (f *lotsFakePluggy) set(results []map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.results = results
}

func newLotsFakePluggy(t *testing.T, results []map[string]any) (*lotsFakePluggy, *httptest.Server) {
	t.Helper()
	fake := &lotsFakePluggy{results: results}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/auth":
			_ = json.NewEncoder(w).Encode(map[string]string{"apiKey": "k"})
		case r.URL.Path == "/items/item-1":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "UPDATED"})
		case r.URL.Path == "/investments":
			fake.mu.Lock()
			got := fake.results
			fake.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"totalPages": 1, "results": got})
		case strings.HasPrefix(r.URL.Path, "/investments/") && strings.HasSuffix(r.URL.Path, "/transactions"):
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return fake, srv
}

func newLotsTestService(t *testing.T, srv *httptest.Server) *Service {
	t.Helper()
	return newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      []string{"item-1"},
		PluggyBaseURL:      srv.URL,
	})
}

func runPluggySync(t *testing.T, svc *Service) {
	t.Helper()
	ctx := context.Background()
	jobID, _, err := svc.createJob(ctx, "pluggy", "running", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.runPluggyJob(ctx, jobID); err != nil {
		t.Fatalf("runPluggyJob: %v", err)
	}
}

func cdbLot(id string) map[string]any {
	return map[string]any{
		"id":              id,
		"name":            "CDB - NU FINANCEIRA S.A. - SOCIEDADE DE CREDITO, FINANCIAMENTO E INVESTIMENTO",
		"type":            "FIXED_INCOME",
		"subtype":         "CDB",
		"status":          "ACTIVE",
		"issuer":          "NU FINANCEIRA S.A.",
		"issueDate":       "2026-01-02T03:00:00.000Z",
		"dueDate":         "2028-05-10T03:00:00.000Z",
		"gracePeriodDate": "2026-07-02T03:00:00.000Z",
		"amountOriginal":  543.40,
		"amount":          543.40,
		"balance":         656.14,
		"taxes":           0,
		"taxes2":          12.5,
		"rate":            1.25,
		"rateType":        "PRE_FIXADO",
		"fixedAnnualRate": 10.75,
		"quantity":        54303.4,
		"value":           0.01,
		"updatedAt":       "2026-03-04T05:06:07.000Z",
	}
}

func treasuryLot(id string) map[string]any {
	return map[string]any{
		"id":             id,
		"code":           "BRSTNCNTB666",
		"name":           "NTNB PRINC",
		"type":           "FIXED_INCOME",
		"subtype":        "TREASURY",
		"status":         "ACTIVE",
		"rateType":       "IPCA",
		"dueDate":        "2040-08-15T03:00:00.000Z",
		"amountOriginal": 36000,
		"balance":        34908.4,
		"quantity":       20,
		"value":          1745.42,
	}
}

func lciLot(id string) map[string]any {
	return map[string]any{
		"id":             id,
		"name":           "LCI - BANCO INTER S.A.",
		"type":           "FIXED_INCOME",
		"subtype":        "LCI",
		"status":         "ACTIVE",
		"issuer":         "BANCO INTER S.A.",
		"dueDate":        "2027-06-01T03:00:00.000Z",
		"amountOriginal": 1000,
		"balance":        1000,
	}
}

func stockInvestment(id string) map[string]any {
	return map[string]any{
		"id": id, "code": "BBAS3", "type": "EQUITY", "subtype": "STOCK", "status": "ACTIVE",
		"quantity": 1300, "value": 14.69, "balance": 19097,
	}
}

type pluggyLotRow struct {
	ItemID          string
	PositionTicker  string
	Name            string
	Subtype         string
	Issuer          string
	IssueDate       string
	DueDate         string
	GracePeriodDate string
	AmountOriginal  sql.NullFloat64
	Amount          sql.NullFloat64
	Balance         sql.NullFloat64
	Taxes           sql.NullFloat64
	Taxes2          sql.NullFloat64
	Rate            sql.NullFloat64
	RateType        string
	FixedAnnualRate sql.NullFloat64
	Status          string
	UpdatedAt       sql.NullString
	SyncedAt        string
}

func loadLot(t *testing.T, svc *Service, id string) pluggyLotRow {
	t.Helper()
	var lot pluggyLotRow
	err := svc.DB.QueryRowContext(context.Background(), `
		SELECT item_id, position_ticker, name, subtype, issuer,
			issue_date, due_date, grace_period_date,
			amount_original, amount, balance, taxes, taxes2, rate,
			rate_type, fixed_annual_rate, status, updated_at, synced_at
		FROM fixed_income_lots WHERE id=?`, id).
		Scan(&lot.ItemID, &lot.PositionTicker, &lot.Name, &lot.Subtype, &lot.Issuer,
			&lot.IssueDate, &lot.DueDate, &lot.GracePeriodDate,
			&lot.AmountOriginal, &lot.Amount, &lot.Balance, &lot.Taxes, &lot.Taxes2, &lot.Rate,
			&lot.RateType, &lot.FixedAnnualRate, &lot.Status, &lot.UpdatedAt, &lot.SyncedAt)
	if err != nil {
		t.Fatalf("load lot %s: %v", id, err)
	}
	return lot
}

func lotCount(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM fixed_income_lots`).Scan(&n); err != nil {
		t.Fatalf("count lots: %v", err)
	}
	return n
}

func checkNullableFloat(t *testing.T, lotID, field string, got sql.NullFloat64, want *float64) {
	t.Helper()
	if want == nil {
		if got.Valid {
			t.Errorf("lot %s %s = %v, want NULL", lotID, field, got.Float64)
		}
		return
	}
	if !got.Valid {
		t.Errorf("lot %s %s is NULL, want %v", lotID, field, *want)
		return
	}
	if diff := got.Float64 - *want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("lot %s %s = %v, want %v", lotID, field, got.Float64, *want)
	}
}

func TestPluggyLotsWrittenWithMergedTicker(t *testing.T) {
	secondCDB := cdbLot("cdb-lot-2")
	secondCDB["dueDate"] = "2027-01-02T03:00:00.000Z"
	secondCDB["amountOriginal"] = 270.03
	secondCDB["amount"] = 270.03
	secondCDB["balance"] = 270.12
	secondCDB["taxes"] = 5.0

	results := []map[string]any{
		cdbLot("cdb-lot-1"),
		secondCDB,
		treasuryLot("td-lot-1"),
		stockInvestment("stock-1"),
	}
	_, srv := newLotsFakePluggy(t, results)
	svc := newLotsTestService(t, srv)
	ctx := context.Background()

	runPluggySync(t, svc)

	if got := lotCount(t, svc); got != 3 {
		t.Fatalf("lots = %d, want 3 (2 CDB + 1 Tesouro; the stock must not produce a lot)", got)
	}
	var stockLots int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM fixed_income_lots WHERE id='stock-1'`).Scan(&stockLots); err != nil {
		t.Fatal(err)
	}
	if stockLots != 0 {
		t.Errorf("stock investment produced a lot row")
	}

	// The lot's ticker is the merged position ticker stored in assets/positions.
	tickers, err := svc.positionTickersBySource(ctx, "pluggy")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(tickers, ","), "BBAS3,CDBNUFINANCEIRA,TDIPCA2040"; got != want {
		t.Fatalf("positions = %s, want %s", got, want)
	}

	cases := []struct {
		id             string
		wantTicker     string
		issue, due     string
		grace          string
		amountOriginal *float64
		amount         *float64
		balance        *float64
		taxes          *float64
		taxes2         *float64
		rate           *float64
		fixedAnnual    *float64
	}{
		{"cdb-lot-1", "CDBNUFINANCEIRA", "2026-01-02T03:00:00.000Z", "2028-05-10T03:00:00.000Z", "2026-07-02T03:00:00.000Z",
			fp(543.40), fp(543.40), fp(656.14), fp(0), fp(12.5), fp(1.25), fp(10.75)},
		{"cdb-lot-2", "CDBNUFINANCEIRA", "2026-01-02T03:00:00.000Z", "2027-01-02T03:00:00.000Z", "2026-07-02T03:00:00.000Z",
			fp(270.03), fp(270.03), fp(270.12), fp(5), fp(12.5), fp(1.25), fp(10.75)},
		// Absent Pluggy numbers stay NULL; grace period date absent stays ''.
		{"td-lot-1", "TDIPCA2040", "", "2040-08-15T03:00:00.000Z", "",
			fp(36000), nil, fp(34908.4), nil, nil, nil, nil},
	}
	for _, c := range cases {
		lot := loadLot(t, svc, c.id)
		if lot.PositionTicker != c.wantTicker {
			t.Errorf("lot %s position_ticker = %q, want merged %q", c.id, lot.PositionTicker, c.wantTicker)
		}
		if lot.ItemID != "item-1" {
			t.Errorf("lot %s item_id = %q, want item-1", c.id, lot.ItemID)
		}
		if lot.IssueDate != c.issue || lot.DueDate != c.due || lot.GracePeriodDate != c.grace {
			t.Errorf("lot %s dates issue=%q due=%q grace=%q, want %q/%q/%q", c.id, lot.IssueDate, lot.DueDate, lot.GracePeriodDate, c.issue, c.due, c.grace)
		}
		if lot.Status != "ACTIVE" {
			t.Errorf("lot %s status = %q, want ACTIVE", c.id, lot.Status)
		}
		checkNullableFloat(t, c.id, "amount_original", lot.AmountOriginal, c.amountOriginal)
		checkNullableFloat(t, c.id, "amount", lot.Amount, c.amount)
		checkNullableFloat(t, c.id, "balance", lot.Balance, c.balance)
		checkNullableFloat(t, c.id, "taxes", lot.Taxes, c.taxes)
		checkNullableFloat(t, c.id, "taxes2", lot.Taxes2, c.taxes2)
		checkNullableFloat(t, c.id, "rate", lot.Rate, c.rate)
		checkNullableFloat(t, c.id, "fixed_annual_rate", lot.FixedAnnualRate, c.fixedAnnual)
	}

	td := loadLot(t, svc, "td-lot-1")
	if td.Name != "NTNB PRINC" || td.Subtype != "TREASURY" || td.RateType != "IPCA" {
		t.Errorf("td lot fields: name=%q subtype=%q rate_type=%q", td.Name, td.Subtype, td.RateType)
	}
	cdb := loadLot(t, svc, "cdb-lot-1")
	if cdb.Issuer != "NU FINANCEIRA S.A." || cdb.Subtype != "CDB" || cdb.RateType != "PRE_FIXADO" {
		t.Errorf("cdb lot fields: issuer=%q subtype=%q rate_type=%q", cdb.Issuer, cdb.Subtype, cdb.RateType)
	}
}

func TestPluggyLotsKeepWithdrawn(t *testing.T) {
	withdrawn := treasuryLot("td-lot-1")
	withdrawn["status"] = "TOTAL_WITHDRAWAL"
	withdrawn["quantity"] = 0
	withdrawn["balance"] = 0

	_, srv := newLotsFakePluggy(t, []map[string]any{cdbLot("cdb-lot-1"), withdrawn})
	svc := newLotsTestService(t, srv)
	ctx := context.Background()

	runPluggySync(t, svc)

	if got := lotCount(t, svc); got != 2 {
		t.Fatalf("lots = %d, want 2", got)
	}
	lot := loadLot(t, svc, "td-lot-1")
	if lot.Status != "TOTAL_WITHDRAWAL" {
		t.Errorf("withdrawn lot status = %q, want TOTAL_WITHDRAWAL", lot.Status)
	}
	if lot.PositionTicker != "TDIPCA2040" {
		t.Errorf("withdrawn lot position_ticker = %q, want TDIPCA2040", lot.PositionTicker)
	}
	// The withdrawn lot is stored as a lot, but not as a held position.
	tickers, err := svc.positionTickersBySource(ctx, "pluggy")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tickers, ","); got != "CDBNUFINANCEIRA" {
		t.Errorf("positions = %s, want only CDBNUFINANCEIRA", got)
	}
}

func TestPluggyLotsResyncUpdatesAndNeverDeletes(t *testing.T) {
	fake, srv := newLotsFakePluggy(t, []map[string]any{
		cdbLot("cdb-lot-1"),
		treasuryLot("td-lot-1"),
		lciLot("lci-lot-1"),
	})
	svc := newLotsTestService(t, srv)
	ctx := context.Background()

	runPluggySync(t, svc)
	if got := lotCount(t, svc); got != 3 {
		t.Fatalf("after first sync lots = %d, want 3", got)
	}
	before := loadLot(t, svc, "lci-lot-1")

	// Second sync: CDB goes ACTIVE -> TOTAL_WITHDRAWAL with a new balance,
	// the LCI lot is omitted entirely, the bond is unchanged.
	changed := cdbLot("cdb-lot-1")
	changed["status"] = "TOTAL_WITHDRAWAL"
	changed["balance"] = 700.0
	changed["updatedAt"] = "2026-03-05T05:06:07.000Z"
	fake.set([]map[string]any{changed, treasuryLot("td-lot-1")})

	runPluggySync(t, svc)

	if got := lotCount(t, svc); got != 3 {
		t.Fatalf("after second sync lots = %d, want 3 (union: nothing deleted, nothing duplicated)", got)
	}
	var distinct int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT id) FROM fixed_income_lots`).Scan(&distinct); err != nil {
		t.Fatal(err)
	}
	if distinct != 3 {
		t.Errorf("distinct lot ids = %d, want 3", distinct)
	}

	a := loadLot(t, svc, "cdb-lot-1")
	if a.Status != "TOTAL_WITHDRAWAL" {
		t.Errorf("cdb lot status after resync = %q, want TOTAL_WITHDRAWAL", a.Status)
	}
	checkNullableFloat(t, "cdb-lot-1", "balance", a.Balance, fp(700))

	b := loadLot(t, svc, "td-lot-1")
	if b.Status != "ACTIVE" {
		t.Errorf("td lot status after resync = %q, want ACTIVE", b.Status)
	}
	checkNullableFloat(t, "td-lot-1", "balance", b.Balance, fp(34908.4))

	omitted := loadLot(t, svc, "lci-lot-1")
	if omitted.Status != before.Status || omitted.Balance != before.Balance || omitted.SyncedAt != before.SyncedAt {
		t.Errorf("omitted lot changed: before=%+v after=%+v", before, omitted)
	}
	if omitted.PositionTicker != before.PositionTicker || omitted.DueDate != before.DueDate {
		t.Errorf("omitted lot changed: before=%+v after=%+v", before, omitted)
	}
}

func TestPluggyLotsUpdatedAtNullWhenMissing(t *testing.T) {
	without := cdbLot("cdb-no-updated-at")
	delete(without, "updatedAt")
	explicitNull := treasuryLot("td-null-updated-at")
	explicitNull["updatedAt"] = nil

	_, srv := newLotsFakePluggy(t, []map[string]any{
		cdbLot("cdb-with-updated-at"),
		without,
		explicitNull,
	})
	svc := newLotsTestService(t, srv)
	ctx := context.Background()

	runPluggySync(t, svc)

	cases := []struct {
		id        string
		wantValid bool
		want      string
	}{
		{"cdb-with-updated-at", true, "2026-03-04T05:06:07.000Z"},
		{"cdb-no-updated-at", false, ""},
		{"td-null-updated-at", false, ""},
	}
	for _, c := range cases {
		lot := loadLot(t, svc, c.id)
		if lot.UpdatedAt.Valid != c.wantValid {
			t.Errorf("lot %s updated_at valid=%v (%q), want valid=%v", c.id, lot.UpdatedAt.Valid, lot.UpdatedAt.String, c.wantValid)
			continue
		}
		if c.wantValid && lot.UpdatedAt.String != c.want {
			t.Errorf("lot %s updated_at = %q, want %q", c.id, lot.UpdatedAt.String, c.want)
		}
		// Explicit SQL-level check: NULL, never ''.
		var isNull bool
		if err := svc.DB.QueryRowContext(ctx, `SELECT updated_at IS NULL FROM fixed_income_lots WHERE id=?`, c.id).Scan(&isNull); err != nil {
			t.Fatal(err)
		}
		if isNull == c.wantValid {
			t.Errorf("lot %s updated_at IS NULL = %v, want %v", c.id, isNull, !c.wantValid)
		}
	}
}

func TestPluggyLotsWriteFailureKeepsPositions(t *testing.T) {
	// The marker sits in item_id: a value that is bound by the failing INSERT
	// but takes no part in the ticker, so it would show up if the error text
	// ever echoed bound values.
	const marker = "RESPONSE-BODY-SECRET-MARKER"
	cdb := cdbLot("cdb-lot-1")
	cdb["itemId"] = marker
	stock := stockInvestment("stock-1")

	_, srv := newLotsFakePluggy(t, []map[string]any{cdb, stock})
	svc := newLotsTestService(t, srv)
	ctx := context.Background()

	if _, err := svc.DB.ExecContext(ctx, `DROP TABLE fixed_income_lots`); err != nil {
		t.Fatalf("drop lots table: %v", err)
	}

	var logBuf bytes.Buffer
	prevLog := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prevLog)

	jobID, _, err := svc.createJob(ctx, "pluggy", "running", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.runPluggyJob(ctx, jobID); err != nil {
		t.Fatalf("runPluggyJob must not fail on a lots write error, got %v", err)
	}

	job, err := svc.GetLatestImportJob(ctx, []string{"pluggy"})
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "completed" {
		t.Errorf("job status = %q (detail %q), want completed", job.Status, job.Detail)
	}
	if !strings.HasPrefix(job.Detail, "Imported 2 positions from Pluggy (0 skipped), lots not saved (") {
		t.Errorf("job detail %q does not start with the positions summary followed by the lots failure", job.Detail)
	}
	if strings.Contains(job.Detail, marker) {
		t.Errorf("job detail leaks response body text: %q", job.Detail)
	}
	if strings.Contains(logBuf.String(), marker) {
		t.Errorf("log leaks response body text: %q", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), "lots") {
		t.Errorf("log %q does not mention the lots failure", logBuf.String())
	}

	tickers, err := svc.positionTickersBySource(ctx, "pluggy")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(tickers, ","), "BBAS3,CDBNUFINANCEIRA"; got != want {
		t.Errorf("positions = %s, want %s (positions sync must survive a lots failure)", got, want)
	}
}

// Lots are never deleted, so a lot without an id must be skipped: it would
// otherwise be stored under key ” and shared by every id-less investment.
func TestPluggyLotsSkipWithoutID(t *testing.T) {
	_, srv := newLotsFakePluggy(t, []map[string]any{
		cdbLot("cdb-with-id"),
		cdbLot(""),
		treasuryLot("  "),
	})
	svc := newLotsTestService(t, srv)

	var logBuf bytes.Buffer
	prevLog := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prevLog)

	runPluggySync(t, svc)

	if got := lotCount(t, svc); got != 1 {
		t.Errorf("lots stored = %d, want 1 (only the lot with an id)", got)
	}
	var blank int
	if err := svc.DB.QueryRow(`SELECT count(*) FROM fixed_income_lots WHERE trim(id) = ''`).Scan(&blank); err != nil {
		t.Fatal(err)
	}
	if blank != 0 {
		t.Errorf("%d lots stored under a blank id", blank)
	}
	if !strings.Contains(logBuf.String(), "skipped 2 without id") {
		t.Errorf("log %q does not report the skipped lots", logBuf.String())
	}
}

func TestPluggyLotsSyncedAtFormat(t *testing.T) {
	_, srv := newLotsFakePluggy(t, []map[string]any{
		cdbLot("cdb-lot-1"),
		treasuryLot("td-lot-1"),
		lciLot("lci-lot-1"),
	})
	svc := newLotsTestService(t, srv)
	ctx := context.Background()

	runPluggySync(t, svc)

	rows, err := svc.DB.QueryContext(ctx, `SELECT synced_at FROM fixed_income_lots ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	format := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`)
	stamps := make([]string, 0)
	for rows.Next() {
		var stamp string
		if err := rows.Scan(&stamp); err != nil {
			t.Fatal(err)
		}
		stamps = append(stamps, stamp)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(stamps) != 3 {
		t.Fatalf("lots = %d, want 3", len(stamps))
	}
	for _, stamp := range stamps {
		if !format.MatchString(stamp) {
			t.Errorf("synced_at %q does not match ^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}Z$", stamp)
		}
		if stamp != stamps[0] {
			t.Errorf("synced_at %q differs from %q within one run (want one stamp per run)", stamp, stamps[0])
		}
	}
}
