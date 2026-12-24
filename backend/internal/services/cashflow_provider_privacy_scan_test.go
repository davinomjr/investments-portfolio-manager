package services

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Fake data only. The provider item's markers, descriptions, id and dollar amounts must stay out of every log,
// job detail and column that is not meant to hold them. Descriptions and amounts are stored on transactions by
// design, so those columns and the item id columns are the only exclusions.

const (
	privScanFxAmount      = "123.45"
	privScanFxDescription = "Rsu Vesting Fake"
	privScanFxBroker      = "Broker Transfer Fake"
)

// privScanNeedles are the values that must not appear outside the excluded columns, matched without case.
var privScanNeedles = []string{
	readyJobProvider,
	readyJobRSUMarker,
	readyJobBrokerMark,
	privScanFxDescription,
	privScanFxBroker,
	privScanFxAmount,
}

// privScanExcluded reports a column that is meant to hold a needle: transaction descriptions and amounts, and any
// item id column.
func privScanExcluded(table, column string) bool {
	if column == "item_id" {
		return true
	}
	return table == "transactions" && (column == "description" || column == "description_raw" || column == "amount")
}

// privScanHits returns the needles found in text, matched without case.
func privScanHits(text string) []string {
	folded := strings.ToLower(text)
	var hits []string
	for _, n := range privScanNeedles {
		if strings.Contains(folded, strings.ToLower(n)) {
			hits = append(hits, n)
		}
	}
	return hits
}

// privScanDatabase reads every column of every table except the excluded ones and returns the needles found, with
// the table and column they were found in, and the number of cells scanned.
func privScanDatabase(t *testing.T, db *sql.DB) ([]string, int) {
	t.Helper()
	var hits []string
	cells := 0
	for _, table := range piiTableNames(t, db) {
		cols := piiColumnNames(t, db, table)
		rows, err := db.Query(fmt.Sprintf("SELECT * FROM %s", piiQuoteIdent(table)))
		if err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
		names, err := rows.Columns()
		if err != nil {
			rows.Close()
			t.Fatalf("columns of %s: %v", table, err)
		}
		if len(names) != len(cols) {
			rows.Close()
			t.Fatalf("column count of %s: %d from the query, %d from the schema", table, len(names), len(cols))
		}
		for rows.Next() {
			vals := make([]any, len(names))
			ptrs := make([]any, len(names))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				t.Fatalf("scan %s: %v", table, err)
			}
			for i, v := range vals {
				if privScanExcluded(table, names[i]) || v == nil {
					continue
				}
				cells++
				for _, hit := range privScanHits(fmt.Sprint(v)) {
					hits = append(hits, fmt.Sprintf("%s.%s contains %q", table, names[i], hit))
				}
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatalf("rows of %s: %v", table, err)
		}
		rows.Close()
	}
	return hits, cells
}

// privScanFxPage serves the dollar account with a distinct amount and the RSU and broker texts.
func privScanFxPage(env *accountsJobEnv) {
	raws := []string{
		readyJobDollarTx("tx-privscan-broker-1", "2026-12-06T15:00:00.000Z", privScanFxBroker, "DEBIT", -123.45),
		readyJobDollarTx("tx-privscan-rsu-1", "2026-12-05T15:00:00.000Z", privScanFxDescription, "CREDIT", 10),
	}
	env.fake.configure(func(f *accountsJobFake) {
		f.txPages[readyJobDollarAcc] = map[string]string{"": accountsJobTxPage("", raws...)}
	})
}

// The provider path in every state the job can reach: the rate fetch fails, then succeeds and opens the gate.
// Nothing outside the excluded columns and the log may hold a needle, and the job details are checked too.
func TestProviderPrivacyScanOverLogsDetailsAndColumns(t *testing.T) {
	cbDown := true
	logs := captureStandardLog(t)
	env := readyJobEnv(t, true, &cbDown)
	privScanFxPage(env)

	first := env.runJob()
	cbDown = false
	env.clock = env.clock.Add(24 * time.Hour)
	second := env.runJob()
	if readyJobGateStamp(t, env) == "" {
		t.Fatalf("gate not open after the second run; the scan would not cover the ready state (job %q)", second.status)
	}

	for i, out := range []accountsJobOutcome{first, second} {
		if hits := privScanHits(out.detail); len(hits) > 0 {
			t.Errorf("run %d job detail contains %q", i+1, hits)
		}
		if out.err != nil {
			if hits := privScanHits(out.err.Error()); len(hits) > 0 {
				t.Errorf("run %d error contains %q", i+1, hits)
			}
		}
	}
	if hits := privScanHits(logs.String()); len(hits) > 0 {
		t.Errorf("captured log contains %q", hits)
	}
	hits, cells := privScanDatabase(t, env.svc.DB)
	if len(hits) > 0 {
		t.Errorf("stored columns hold needles:\n%s", strings.Join(hits, "\n"))
	}
	if cells == 0 {
		t.Fatalf("scanned no cells")
	}
}
