package services

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Shared privacy scan (PR 13, Test 11). Fake data only: the four CPFs below
// are obviously fake. The scan reads every table that sqlite_master lists,
// every column of it (CAST to TEXT, so INTEGER and REAL values and
// numeric-looking text are covered), every import_jobs.detail, and any
// captured text the caller passes in (log output, job errors). A hit names
// where it was found and the needle label. It never carries the value.

// privacyFakeCPF is one fake document in the two spellings Pluggy may send.
type privacyFakeCPF struct {
	formatted string
	digits    string
}

var privacyFakeCPFs = []privacyFakeCPF{
	{formatted: "111.111.111-11", digits: "11111111111"},
	{formatted: "222.222.222-22", digits: "22222222222"},
	{formatted: "333.333.333-33", digits: "33333333333"},
	{formatted: "444.444.444-44", digits: "44444444444"},
}

// piiNeedle is one detector. label is the only thing a report names.
type piiNeedle struct {
	label string
	match func(text string) bool
}

// privacyNeedles returns the detectors every privacy test uses: each fake
// CPF in formatted and digits-only form, a generic formatted-CPF shape, and
// a bare 11-digit run that is one of the fake CPFs and not adjacent to other
// digits. There is deliberately no generic bare-11-digit detector: ids and
// timestamps would match it.
func privacyNeedles() []piiNeedle {
	var needles []piiNeedle
	bare := make([]string, 0, len(privacyFakeCPFs))
	for i, cpf := range privacyFakeCPFs {
		n := i + 1
		needles = append(needles,
			piiNeedle{label: fmt.Sprintf("cpf%d formatted", n), match: literalNeedle(cpf.formatted)},
			piiNeedle{label: fmt.Sprintf("cpf%d digits", n), match: literalNeedle(cpf.digits)},
		)
		bare = append(bare, cpf.digits)
	}
	bareRun := regexp.MustCompile(`(?:^|\D)(?:` + strings.Join(bare, "|") + `)(?:\D|$)`)
	anyFormatted := regexp.MustCompile(`\d{3}\.\d{3}\.\d{3}-\d{2}`)
	return append(needles,
		piiNeedle{label: "any formatted CPF shape", match: anyFormatted.MatchString},
		piiNeedle{label: "bare fake CPF run", match: bareRun.MatchString},
	)
}

func literalNeedle(value string) func(string) bool {
	return func(text string) bool { return strings.Contains(text, value) }
}

// piiHit is one needle match: where it was found and which needle matched.
type piiHit struct {
	where string
	label string
}

// piiScanReport is the result of one scan.
type piiScanReport struct {
	// rows is the number of rows scanned per table, for every table that
	// sqlite_master lists (empty tables included, with 0).
	rows map[string]int
	// jobDetails is the number of import_jobs rows whose detail was scanned.
	jobDetails int
	hits       []piiHit
}

func (r *piiScanReport) addHit(where, label string) {
	hit := piiHit{where: where, label: label}
	for _, existing := range r.hits {
		if existing == hit {
			return
		}
	}
	r.hits = append(r.hits, hit)
}

// scanText checks one captured text (a log, a job error, a job detail)
// against every needle and records the matching labels under where.
func (r *piiScanReport) scanText(where, text string, needles []piiNeedle) {
	for _, needle := range needles {
		if needle.match(text) {
			r.addHit(where, needle.label)
		}
	}
}

func (r piiScanReport) hitCount() int { return len(r.hits) }

func (r piiScanReport) hasHit(where, label string) bool {
	for _, hit := range r.hits {
		if hit.where == where && hit.label == label {
			return true
		}
	}
	return false
}

// String lists the rows scanned per table and every hit as "HIT where:
// needle label". It never includes a scanned value.
func (r piiScanReport) String() string {
	var b strings.Builder
	tables := make([]string, 0, len(r.rows))
	for name := range r.rows {
		tables = append(tables, name)
	}
	sort.Strings(tables)
	for _, name := range tables {
		fmt.Fprintf(&b, "table %s: %d rows scanned\n", name, r.rows[name])
	}
	fmt.Fprintf(&b, "import_jobs details scanned: %d\n", r.jobDetails)
	if len(r.hits) == 0 {
		b.WriteString("hits: none\n")
	}
	for _, hit := range r.hits {
		fmt.Fprintf(&b, "HIT %s: needle %s\n", hit.where, hit.label)
	}
	return b.String()
}

// scanDatabaseForPII scans every table sqlite_master lists, every column of
// each table, and every import_jobs.detail.
//
// Attribution: import_jobs is read only for rows with id > sinceJobID, the
// rows the calling scenario created. Earlier rows were scanned by the
// scenario that created them, so a leak is blamed on the scenario that
// wrote it. The other tables are read in full on every scan; that is safe
// because each scenario fails on its first hit, so the first failing
// scenario is the one whose writes introduced the value.
func scanDatabaseForPII(t *testing.T, db *sql.DB, needles []piiNeedle, sinceJobID int64) piiScanReport {
	t.Helper()
	ctx := context.Background()
	report := piiScanReport{rows: map[string]int{}}
	for _, table := range piiTableNames(t, db) {
		columns := piiColumnNames(t, db, table)
		selects := make([]string, len(columns))
		for i, column := range columns {
			selects[i] = "CAST(" + piiQuoteIdent(column) + " AS TEXT)"
		}
		query := "SELECT " + strings.Join(selects, ", ") + " FROM " + piiQuoteIdent(table)
		var args []any
		if table == "import_jobs" {
			query += " WHERE id > ?"
			args = append(args, sinceJobID)
		}
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			t.Fatalf("scan table %s: query failed: %v", table, err)
		}
		report.rows[table] = 0
		for rows.Next() {
			values := make([]sql.NullString, len(columns))
			dest := make([]any, len(columns))
			for i := range values {
				dest[i] = &values[i]
			}
			if err := rows.Scan(dest...); err != nil {
				rows.Close()
				t.Fatalf("scan table %s: read row failed: %v", table, err)
			}
			report.rows[table]++
			for i, value := range values {
				if value.Valid {
					report.scanText(table+"."+columns[i], value.String, needles)
				}
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatalf("scan table %s: rows failed: %v", table, err)
		}
		rows.Close()
	}

	jobs, err := db.QueryContext(ctx, `SELECT id, COALESCE(detail, '') FROM import_jobs WHERE id > ? ORDER BY id`, sinceJobID)
	if err != nil {
		t.Fatalf("scan import_jobs details: query failed: %v", err)
	}
	defer jobs.Close()
	for jobs.Next() {
		var id int64
		var detail string
		if err := jobs.Scan(&id, &detail); err != nil {
			t.Fatalf("scan import_jobs details: read row failed: %v", err)
		}
		report.jobDetails++
		report.scanText("import_jobs.detail", detail, needles)
	}
	if err := jobs.Err(); err != nil {
		t.Fatalf("scan import_jobs details: rows failed: %v", err)
	}
	return report
}

// piiTableNames lists the tables from sqlite_master. Nothing is hard-coded.
func piiTableNames(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("list tables: read row: %v", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list tables: rows: %v", err)
	}
	return names
}

// piiColumnNames enumerates every column of table with PRAGMA table_info.
func piiColumnNames(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatalf("columns of %s: %v", table, err)
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("columns of %s: read row: %v", table, err)
		}
		columns = append(columns, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("columns of %s: rows: %v", table, err)
	}
	if len(columns) == 0 {
		t.Fatalf("columns of %s: none found", table)
	}
	return columns
}

func piiQuoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// requirePrivacyCoverage checks that the scan covered exactly the tables
// sqlite_master lists (read here with a separate Go filter), and that each
// table in mustHaveRows was scanned with at least one row.
func requirePrivacyCoverage(t *testing.T, db *sql.DB, report piiScanReport, mustHaveRows ...string) {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatalf("list sqlite_master tables: %v", err)
	}
	defer rows.Close()
	master := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("list sqlite_master tables: read row: %v", err)
		}
		if !strings.HasPrefix(name, "sqlite_") {
			master[name] = true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list sqlite_master tables: rows: %v", err)
	}
	for name := range master {
		if _, scanned := report.rows[name]; !scanned {
			t.Errorf("sqlite_master table %s was not scanned", name)
		}
	}
	for name := range report.rows {
		if !master[name] {
			t.Errorf("scanned table %s is not in sqlite_master", name)
		}
	}
	for _, name := range mustHaveRows {
		if report.rows[name] == 0 {
			t.Errorf("table %s: no rows scanned, want at least one", name)
		}
	}
}

// privacyLogCapture holds everything the standard logger writes during a
// scenario. The services package logs only through the standard log
// package (no log.New, no other logger), so this is the complete log.
type privacyLogCapture struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *privacyLogCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(p)
}

func (c *privacyLogCapture) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// captureStandardLog redirects the standard logger into a buffer until the
// test (and its subtests) finish, then restores the previous output.
func captureStandardLog(t *testing.T) *privacyLogCapture {
	t.Helper()
	capture := &privacyLogCapture{}
	previous := log.Writer()
	log.SetOutput(capture)
	t.Cleanup(func() { log.SetOutput(previous) })
	return capture
}
