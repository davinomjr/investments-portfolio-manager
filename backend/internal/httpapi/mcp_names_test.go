package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/redact"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// namesTypes are the asset types the seeded names cycle through, so each type holds one.
var namesTypes = []string{"stock", "fii", "etf_or_fii", "etf", "bdr", "fund", "other", "government_bond",
	"fixed_income", "international_stock", "international_etf", "international_bond", "international_option",
	"international_future", "international_cash", "international_warrant"}

// namesFormOf is a text as a ticker would hold it: capitals, letters and digits only.
func namesFormOf(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// namesFormMin is the shortest ticker form that is checked. Shorter ones, such as the two digits
// of a full-width number, occur in ordinary text.
const namesFormMin = 10

// namesShows reports whether text appears in s as a number of its own. A digit touching either
// end makes it part of a longer number, which the phone rule keeps, as it keeps a longer one.
func namesShows(s, text string) bool {
	for from := 0; ; {
		i := strings.Index(s[from:], text)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(text)
		before, _ := utf8.DecodeLastRuneInString(s[:start])
		after, _ := utf8.DecodeRuneInString(s[end:])
		if !(start > 0 && unicode.IsDigit(before)) && !(end < len(s) && unicode.IsDigit(after)) {
			return true
		}
		from = start + 1
	}
}

// namesSeed stores each text in every place a name reaches the tools: a company name, a broker or
// a removed position, an account name, a transaction description, a deposit's product and issuer.
func namesSeed(t *testing.T, d *sql.DB, texts []string) {
	t.Helper()
	var bank string
	if err := d.QueryRow(`SELECT id FROM accounts WHERE type = 'BANK' ORDER BY id LIMIT 1`).Scan(&bank); err != nil {
		t.Fatalf("account: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for i, text := range texts {
		n := fmt.Sprintf("%02d", i)
		ticker, assetType := "SEED"+n, namesTypes[i%len(namesTypes)]
		posExec(t, d, `INSERT INTO assets(ticker, asset_type, currency) VALUES(?, ?, 'BRL')`, ticker, assetType)
		posExec(t, d, `INSERT INTO asset_metadata(asset_id, company_name, last_updated) VALUES(`+posTickerID+`, ?, ?)`, ticker, text, now)
		if i%2 == 0 {
			posExec(t, d, `INSERT INTO positions(user_id, asset_id, quantity, avg_price, broker, source, last_updated, hidden)
				VALUES(1, `+posTickerID+`, 1, 1, ?, 'pluggy', ?, 0)`, ticker, text, now)
		} else {
			namesSnapshot(t, d, histDay(3), ticker, assetType, now)
		}
		posExec(t, d, `INSERT INTO accounts(id, item_id, type, subtype, name, marketing_name, currency, balance, updated_at, synced_at)
			SELECT ?, item_id, type, subtype, ?, marketing_name, currency, balance, updated_at, synced_at FROM accounts WHERE id = ?`,
			"seedacct"+n, text, bank)
		if err := testfixture.InsertTransaction(t, d, testfixture.Row{ID: "seed-tx-" + n, AccountID: "seedacct" + n,
			Date: fmt.Sprintf("2025-03-%02d", i+1), Description: testfixture.Description(text), Amount: -1, Type: "DEBIT", Status: "POSTED"}); err != nil {
			t.Fatalf("transaction: %v", err)
		}
		posExec(t, d, `INSERT INTO fixed_income_lots(id, item_id, position_ticker, name, subtype, issuer, issue_date, due_date,
				grace_period_date, amount_original, amount, balance, taxes, taxes2, rate, rate_type, fixed_annual_rate, status, updated_at, synced_at)
			SELECT ?, item_id, position_ticker, ?, subtype, ?, issue_date, due_date, grace_period_date, amount_original, amount,
				balance, taxes, taxes2, rate, rate_type, fixed_annual_rate, status, updated_at, synced_at
			FROM fixed_income_lots ORDER BY id LIMIT 1`, "seedlot"+n, text, text)
	}
	namesVerify(t, d, texts)
}

// namesSnapshot records a position as held on a day, so the tools list it as removed.
func namesSnapshot(t *testing.T, d *sql.DB, day, ticker, assetType, at string) {
	t.Helper()
	posExec(t, d, `INSERT INTO position_snapshots(snapshot_date, ticker, asset_type, currency, quantity, avg_price, cost_basis_brl, market_value_brl, quote_status, captured_at)
		VALUES(?, ?, ?, 'BRL', 1, 1, 1, 1, 'live', ?)`, day, ticker, assetType, at)
}

// namesCheck is one place a seeded text must be found: its name, a query and its argument.
type namesCheck struct {
	place, query, arg string
}

// namesVerify reads each seeded text back from every place it was written. A fill that stored
// nothing fails here, before any tool is read, so the checks below cannot pass on an empty database.
func namesVerify(t *testing.T, d *sql.DB, texts []string) {
	t.Helper()
	for i, text := range texts {
		held := namesCheck{"broker", `SELECT COUNT(*) FROM positions WHERE broker = ?`, text}
		if i%2 == 1 {
			held = namesCheck{"removed position", `SELECT COUNT(*) FROM position_snapshots WHERE ticker = ?`, fmt.Sprintf("SEED%02d", i)}
		}
		for _, c := range []namesCheck{
			{"company name", `SELECT COUNT(*) FROM asset_metadata WHERE company_name = ?`, text},
			{"account name", `SELECT COUNT(*) FROM accounts WHERE name = ?`, text},
			{"description", `SELECT COUNT(*) FROM transactions WHERE description = ?`, testfixture.Description(text)},
			{"product", `SELECT COUNT(*) FROM fixed_income_lots WHERE name = ?`, text},
			{"issuer", `SELECT COUNT(*) FROM fixed_income_lots WHERE issuer = ?`, text},
			held,
		} {
			var count int
			if err := d.QueryRow(c.query, c.arg).Scan(&count); err != nil || count == 0 {
				t.Fatalf("%q not stored as the %s (%d, %v)", text, c.place, count, err)
			}
		}
	}
}

type namesPage struct {
	Sections []struct {
		Name string           `json:"name"`
		Rows []map[string]any `json:"rows"`
	} `json:"sections"`
	Next string `json:"next"`
}

// namesRead calls one tool and follows next to the end. It returns the text of every page and
// the rows of every section, by section name.
func namesRead(t *testing.T, s *posSite, tool string, args map[string]any) (string, map[string][]map[string]any) {
	t.Helper()
	var body strings.Builder
	rows := map[string][]map[string]any{}
	next := ""
	for range 50 {
		a := map[string]any{}
		maps.Copy(a, args)
		if next != "" {
			a["next"] = next
		}
		res, err := s.client.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: a})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		text := res.Content[0].(*mcp.TextContent).Text
		if res.IsError {
			t.Fatalf("%s failed: %s", tool, text)
		}
		body.WriteString(text)
		var page namesPage
		if err := json.Unmarshal([]byte(text), &page); err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		for _, sec := range page.Sections {
			rows[sec.Name] = append(rows[sec.Name], sec.Rows...)
		}
		if page.Next == "" {
			return body.String(), rows
		}
		next = page.Next
	}
	t.Fatalf("%s: more than 50 pages", tool)
	return "", nil
}

// namesKeys are an email and a random key, which the name rule hides with the phone numbers.
// Each lead is the part that cleaning only phones and digit runs would leave visible.
var namesKeys = []struct{ text, lead string }{
	{"ana.silva@example.com", "ana.silva@example.com"},
	{"123e4567-e89b-12d3-a456-426614174000", "123e4567-e89b"},
}

// TestMCPNamesAreCleaned seeds every hidden text and every near-miss that is short enough, then
// reads all eight tools to the last page. No hidden text may appear, raw or in the form of a ticker.
func TestMCPNamesAreCleaned(t *testing.T) {
	d, _ := seedMCPDatabase(t)
	var phones, near []string
	for _, h := range testfixture.PhoneHidden {
		phones = append(phones, h.Text)
	}
	for _, h := range testfixture.PhoneNearMisses {
		if h.IsNameLength() {
			near = append(near, h.Text)
		}
	}
	// Even positions reach a broker and a company name, so the email and the key are both seeded there.
	seeded := append([]string{namesKeys[0].text, phones[0], namesKeys[1].text}, phones[1:]...)
	hidden := append([]string{}, phones...)
	for _, k := range namesKeys {
		hidden = append(hidden, k.text)
	}
	namesSeed(t, d, append(seeded, near...))
	s := posStart(t, d, posPrices{})

	bodies := map[string]string{}
	rows := map[string]map[string][]map[string]any{}
	for tool, args := range map[string]map[string]any{
		"check_connection":         nil,
		"get_cash_flow_overview":   nil,
		"get_spending_by_category": nil,
		"get_commitments":          nil,
		"list_transactions":        {"month": "2025-03"},
		"get_positions":            nil,
		"get_fixed_income_lots":    nil,
		"get_portfolio_history":    {"interval": "monthly"},
	} {
		bodies[tool], rows[tool] = namesRead(t, s, tool, args)
	}
	for tool, body := range bodies {
		for _, k := range namesKeys {
			if namesShows(body, k.lead) {
				t.Errorf("%s shows %q of %q", tool, k.lead, k.text)
			}
		}
		form := namesFormOf(body)
		for _, text := range hidden {
			if namesShows(body, text) {
				t.Errorf("%s shows %q", tool, text)
			}
			if f := namesFormOf(text); len(f) >= namesFormMin && namesShows(form, f) {
				t.Errorf("%s shows %q as the ticker form %q", tool, text, f)
			}
		}
		// A ticker on its own, without the number a repeated name gets, must not be a hidden form.
		for _, list := range rows[tool] {
			for _, r := range list {
				tk, _ := r["ticker"].(string)
				if i := strings.LastIndex(tk, " ("); i > 0 && strings.HasSuffix(tk, ")") {
					tk = tk[:i]
				}
				for _, text := range hidden {
					if f := namesFormOf(text); f != "" && namesFormOf(tk) == f {
						t.Errorf("%s shows the ticker %q of %q", tool, r["ticker"], text)
					}
				}
			}
		}
	}
	for _, tool := range []string{"get_positions", "list_transactions", "get_fixed_income_lots", "get_portfolio_history"} {
		if !strings.Contains(bodies[tool], "[hidden]") {
			t.Errorf("%s shows no placeholder, so the seeded names did not reach it", tool)
		}
	}
	for _, text := range near {
		if want := redact.Name(text); !strings.Contains(bodies["get_fixed_income_lots"], want) {
			t.Errorf("the name %q is not shown as %q", text, want)
		}
	}
}

// Two funds with one name share a number in both tools, before and after one of them is sold. A
// fund named like an exchange ticker takes the number, and the exchange ticker keeps its text.
func TestMCPNamesNumbersAgree(t *testing.T) {
	d := posDatabase(t)
	now := time.Now().UTC().Format(time.RFC3339)
	for _, ticker := range []string{"NUMZZ", "NUMAA", "MADEUPSTOCK", "NUMFUND"} {
		assetType := "fund"
		if ticker == "MADEUPSTOCK" {
			assetType = "stock"
		}
		posExec(t, d, `INSERT INTO assets(ticker, asset_type, currency) VALUES(?, ?, 'BRL')`, ticker, assetType)
		posExec(t, d, `INSERT INTO positions(user_id, asset_id, quantity, avg_price, source, last_updated, hidden)
			VALUES(1, `+posTickerID+`, 1, 1, 'pluggy', ?, 0)`, ticker, now)
	}
	for ticker, name := range map[string]string{"NUMZZ": "Made Up Fund", "NUMAA": "Made Up Fund", "NUMFUND": "Made Up Stock"} {
		posExec(t, d, `INSERT INTO asset_metadata(asset_id, company_name, last_updated) VALUES(`+posTickerID+`, ?, ?)`, ticker, name, now)
	}
	s := posStart(t, d, posPrices{})
	check := func(step string, s *posSite, wantFund, wantRemoved []string) {
		t.Helper()
		_, positions := namesRead(t, s, "get_positions", nil)
		_, history := namesRead(t, s, "get_portfolio_history", map[string]any{"interval": "monthly"})
		if got := namesTickersNamed(positions["positions"], "Made Up Fund"); !slices.Equal(got, wantFund) {
			t.Errorf("%s: positions show %v, want %v", step, got, wantFund)
		}
		if got := namesTickersNamed(history["removed_positions"], "Made Up Fund"); !slices.Equal(got, wantRemoved) {
			t.Errorf("%s: removed positions show %v, want %v", step, got, wantRemoved)
		}
		if got := namesTickersNamed(positions["positions"], "Made Up Stock"); !slices.Equal(got, []string{"MADEUPSTOCK (1)"}) {
			t.Errorf("%s: the fund named like an exchange ticker shows %v", step, got)
		}
	}
	check("before a sale", s, []string{"MADEUPFUND (1)", "MADEUPFUND (2)"}, nil)
	check("repeated", s, []string{"MADEUPFUND (1)", "MADEUPFUND (2)"}, nil)

	posExec(t, d, `DELETE FROM positions WHERE asset_id = `+posTickerID, "NUMZZ")
	namesSnapshot(t, d, histDay(3), "NUMZZ", "fund", now)
	s = posStart(t, d, posPrices{})
	check("after a sale", s, []string{"MADEUPFUND (2)"}, []string{"MADEUPFUND (1)"})
	check("after a sale, repeated", s, []string{"MADEUPFUND (2)"}, []string{"MADEUPFUND (1)"})
}

// namesTickersNamed lists the tickers of the rows with this name, in the order the tool sent them.
func namesTickersNamed(rows []map[string]any, name string) []string {
	out := []string{}
	for _, r := range rows {
		if r["name"] == name {
			out = append(out, r["ticker"].(string))
		}
	}
	return out
}
