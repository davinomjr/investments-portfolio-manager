package connector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"slices"
	"strconv"
	"strings"
)

const (
	// maxResultChars is the size a result text must stay under. Clients accept about 150,000.
	maxResultChars = 100_000
	hashLen        = 16
	noteStartAgain = "the data changed since the earlier page, so no rows are sent; start again without next"
	noteLive       = "figures that move by themselves changed since the earlier page; these rows are of one moment, so start again without next for a fresh set"
)

var errTooLong = errors.New("a single row does not fit in one result")

// row is one entry of a result. Fields named in live change by themselves, such
// as prices, so they are fingerprinted apart from the rest.
type row struct {
	section string
	fields  map[string]any
	live    []string
}

// header is content every page of a result repeats, such as totals. It counts
// toward the size limit but is not fingerprinted, so the caller derives it from the rows.
type header struct {
	Currency       string              `json:"currency,omitempty"`
	Period         *period             `json:"period,omitempty"`
	DateUsed       string              `json:"date_used,omitempty"`
	Sync           *overviewSync       `json:"sync,omitempty"`
	InvestmentSync *investmentSync     `json:"investment_sync,omitempty"`
	Totals         map[string]any      `json:"totals,omitempty"`
	ByAssetType    []assetTypeTotal    `json:"by_asset_type,omitempty"`
	ValidNames     map[string][]string `json:"valid_names,omitempty"`
	Notes          []string            `json:"notes,omitempty"`
}

// page is the JSON text of one result. Rows of consecutive same-named sections share one section entry.
type page struct {
	header
	Sections      []section `json:"sections,omitempty"`
	Next          string    `json:"next,omitempty"`
	DataChanged   bool      `json:"data_changed,omitempty"`
	PricesChanged bool      `json:"prices_changed,omitempty"`
	Note          string    `json:"note,omitempty"`
}

type section struct {
	Name string           `json:"name"`
	Rows []map[string]any `json:"rows"`
}

// reais writes centavos as a decimal number of reais with two places. It works
// on the integer, so no float ever rounds an amount.
func reais(cents int64) json.Number {
	abs := uint64(cents)
	if cents < 0 {
		abs = -abs
	}
	s := strconv.FormatUint(abs, 10)
	if len(s) < 3 {
		s = strings.Repeat("0", 3-len(s)) + s
	}
	out := s[:len(s)-2] + "." + s[len(s)-2:]
	if cents < 0 {
		out = "-" + out
	}
	return json.Number(out)
}

// pageRows returns the JSON text of one result: the rows from the position in
// next on, cut before the row that would make the text reach maxResultChars.
// The next value holds the position and two fingerprints; a change to the rows
// or to args since then gives no rows, and a change to live fields gives the rows.
func pageRows(args map[string]any, head header, rows []row, next string) (string, error) {
	content, live, err := fingerprint(args, rows)
	if err != nil {
		return "", err
	}
	base := page{header: head}
	start := 0
	if next != "" {
		pos, wantContent, wantLive, ok := parseNext(next)
		if !ok || pos > len(rows) || wantContent != content {
			return render(page{DataChanged: true, Note: noteStartAgain})
		}
		start = pos
		if wantLive != live {
			base.PricesChanged = true
			base.Note = noteLive
		}
	}
	fits := func(end int) (bool, error) {
		p := build(base, rows, start, end)
		if end < len(rows) {
			p.Next = makeNext(end, content, live)
		}
		text, err := render(p)
		return len(text) < maxResultChars, err
	}
	end := start
	if start < len(rows) {
		ok, err := fits(start + 1)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", errTooLong
		}
		lo, hi := start+1, len(rows)
		for lo < hi {
			mid := (lo + hi + 1) / 2
			ok, err := fits(mid)
			if err != nil {
				return "", err
			}
			if ok {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		end = lo
	}
	p := build(base, rows, start, end)
	if end < len(rows) {
		p.Next = makeNext(end, content, live)
	}
	return render(p)
}

func build(base page, rows []row, start, end int) page {
	p := base
	for _, r := range rows[start:end] {
		last := len(p.Sections) - 1
		if last >= 0 && p.Sections[last].Name == r.section {
			p.Sections[last].Rows = append(p.Sections[last].Rows, r.fields)
			continue
		}
		p.Sections = append(p.Sections, section{Name: r.section, Rows: []map[string]any{r.fields}})
	}
	return p
}

func render(p page) (string, error) {
	b, err := json.Marshal(p)
	return string(b), err
}

// fingerprint hashes the arguments and every row with its live fields left out,
// and separately the live fields alone.
func fingerprint(args map[string]any, rows []row) (string, string, error) {
	// next is the cursor, not a query argument: it changes on every page, so it is left out.
	query := make(map[string]any, len(args))
	for k, v := range args {
		if k != "next" {
			query[k] = v
		}
	}
	a, err := json.Marshal(query)
	if err != nil {
		return "", "", err
	}
	content, live := sha256.New(), sha256.New()
	writePart(content, a)
	for _, r := range rows {
		static, dynamic := make(map[string]any, len(r.fields)), make(map[string]any)
		for k, v := range r.fields {
			if slices.Contains(r.live, k) {
				dynamic[k] = v
			} else {
				static[k] = v
			}
		}
		s, err := json.Marshal(static)
		if err != nil {
			return "", "", err
		}
		d, err := json.Marshal(dynamic)
		if err != nil {
			return "", "", err
		}
		writePart(content, []byte(r.section))
		writePart(content, s)
		writePart(live, d)
	}
	return digest(content), digest(live), nil
}

// writePart length-prefixes each part, so no two row sequences hash alike.
func writePart(h hash.Hash, b []byte) {
	fmt.Fprintf(h, "%d:", len(b))
	h.Write(b)
}

func digest(h hash.Hash) string {
	return hex.EncodeToString(h.Sum(nil))[:hashLen]
}

func makeNext(end int, content, live string) string {
	return fmt.Sprintf("%d-%s-%s", end, content, live)
}

func parseNext(next string) (int, string, string, bool) {
	parts := strings.Split(next, "-")
	if len(parts) != 3 {
		return 0, "", "", false
	}
	pos, err := strconv.Atoi(parts[0])
	if err != nil || pos < 0 {
		return 0, "", "", false
	}
	return pos, parts[1], parts[2], true
}
