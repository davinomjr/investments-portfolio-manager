package services

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// Tests for maskPaddedCPFRuns and maskDescriptionPII (PR 14b, owner
// decision option A). Fake data only: the own CPF is 111.111.111-11, the
// third party is 333.333.333-33, and the padded forms are "000" + the
// 11 digits. Stars: 14 for a padded run, 11 for a bare CPF, 14 formatted.

const (
	padStars14 = "**************"
	padStars11 = "***********"
	padFormatS = "***.***.***-**"
	// fake padded own CPF: "000" + 11 digits.
	padOwn = "00011111111111"
	// fake bare own CPF.
	padOwnBare = "11111111111"
	// fake padded third-party CPF.
	padThird = "00033333333333"
)

func TestTxMaskPaddedCPFRuns(t *testing.T) {
	cases := []struct {
		name string
		in   string
		// wantPadded is maskPaddedCPFRuns(in); wantDesc is
		// maskDescriptionPII(in), the value the mapper stores.
		wantPadded string
		wantDesc   string
	}{
		{name: "padded run", in: padOwn, wantPadded: padStars14, wantDesc: padStars14},
		{name: "live shape padded in the middle", in: "12 34:56 " + padOwn + " NOME SOBRENOME",
			wantPadded: "12 34:56 " + padStars14 + " NOME SOBRENOME",
			wantDesc:   "12 34:56 " + padStars14 + " NOME SOBRENOME"},
		{name: "padded at start", in: padOwn + " pagamento",
			wantPadded: padStars14 + " pagamento", wantDesc: padStars14 + " pagamento"},
		{name: "padded at end", in: "pagamento " + padOwn,
			wantPadded: "pagamento " + padStars14, wantDesc: "pagamento " + padStars14},
		{name: "two padded runs one space", in: padOwn + " " + padThird,
			wantPadded: padStars14 + " " + padStars14, wantDesc: padStars14 + " " + padStars14},
		{name: "padded next to formatted cpf", in: padOwn + " 111.111.111-11",
			wantPadded: padStars14 + " 111.111.111-11", wantDesc: padStars14 + " " + padFormatS},
		{name: "padded next to bare cpf", in: padOwn + " " + padOwnBare,
			wantPadded: padStars14 + " " + padOwnBare, wantDesc: padStars14 + " " + padStars11},
		{name: "sixteen digits unchanged", in: "1000111111111111", wantPadded: "1000111111111111", wantDesc: "1000111111111111"},
		{name: "thirteen digits unchanged", in: "0001111111111", wantPadded: "0001111111111", wantDesc: "0001111111111"},
		{name: "fifteen digits unchanged", in: "000111111111111", wantPadded: "000111111111111", wantDesc: "000111111111111"},
		{name: "fourteen digits not starting with 000 unchanged", in: "11111111000111",
			wantPadded: "11111111000111", wantDesc: "11111111000111"},
		{name: "fourteen digits starting 00 then non-zero unchanged", in: "00111111111111",
			wantPadded: "00111111111111", wantDesc: "00111111111111"},
		{name: "starting 00 then non-zero inside text unchanged", in: "PIX 00111111111111 fim",
			wantPadded: "PIX 00111111111111 fim", wantDesc: "PIX 00111111111111 fim"},
		{name: "formatted cnpj unchanged", in: "11.111.111/0001-11", wantPadded: "11.111.111/0001-11", wantDesc: "11.111.111/0001-11"},
		{name: "digit before padded run unchanged", in: "5" + padOwn, wantPadded: "5" + padOwn, wantDesc: "5" + padOwn},
		{name: "digit after padded run unchanged", in: padOwn + "9", wantPadded: padOwn + "9", wantDesc: padOwn + "9"},
		{name: "already masked stars unchanged", in: padStars14, wantPadded: padStars14, wantDesc: padStars14},
		{name: "already masked cpf unchanged", in: padFormatS, wantPadded: padFormatS, wantDesc: padFormatS},
		{name: "unicode and text preserved", in: "Pagamento café ☕ " + padOwn + " fim 🎉",
			wantPadded: "Pagamento café ☕ " + padStars14 + " fim 🎉",
			wantDesc:   "Pagamento café ☕ " + padStars14 + " fim 🎉"},
		{name: "padded run inside cnpj text", in: "PIX " + padOwn + " ref 11.111.111/0001-11",
			wantPadded: "PIX " + padStars14 + " ref 11.111.111/0001-11",
			wantDesc:   "PIX " + padStars14 + " ref 11.111.111/0001-11"},
		{name: "padded between two cpfs one char apart", in: "111.111.111-11," + padOwn + ";22222222222",
			wantPadded: "111.111.111-11," + padStars14 + ";22222222222",
			wantDesc:   padFormatS + "," + padStars14 + ";" + padStars11},
		{name: "all zeros fourteen digits", in: "00000000000000", wantPadded: padStars14, wantDesc: padStars14},
		{name: "empty", in: "", wantPadded: "", wantDesc: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := maskPaddedCPFRuns(tc.in)
			if got != tc.wantPadded {
				t.Errorf("maskPaddedCPFRuns(%q) = %q, want %q", tc.in, got, tc.wantPadded)
			}
			if twice := maskPaddedCPFRuns(got); twice != got {
				t.Errorf("maskPaddedCPFRuns not idempotent: once %q, twice %q", got, twice)
			}
			gotDesc := maskDescriptionPII(tc.in)
			if gotDesc != tc.wantDesc {
				t.Errorf("maskDescriptionPII(%q) = %q, want %q", tc.in, gotDesc, tc.wantDesc)
			}
			if twice := maskDescriptionPII(gotDesc); twice != gotDesc {
				t.Errorf("maskDescriptionPII not idempotent: once %q, twice %q", gotDesc, twice)
			}
		})
	}
}

// txPaddedRaw builds one bank DEBIT transaction with the given description
// and descriptionRaw.
func txPaddedRaw(t *testing.T, id, description, descriptionRaw string) json.RawMessage {
	t.Helper()
	d, err := json.Marshal(description)
	if err != nil {
		t.Fatal(err)
	}
	r, err := json.Marshal(descriptionRaw)
	if err != nil {
		t.Fatal(err)
	}
	return json.RawMessage(fmt.Sprintf(
		`{"id":%q,"date":"2026-12-01T03:00:00.000Z","description":%s,"descriptionRaw":%s,"amount":-10,"currencyCode":"BRL","type":"DEBIT","status":"POSTED"}`,
		id, d, r))
}

func TestTxMaskPaddedCPFEndToEnd(t *testing.T) {
	const (
		liveDesc = "12 34:56 " + padOwn + " NOME SOBRENOME"
		liveRaw  = "PIX " + padThird + " ref 111.111.111-11"
		cnpjDesc = "11.111.111/0001-11 11111111000111"
		cnpjRaw  = "PIX 11111111000111 ref 11.111.111/0001-11"
	)
	raws := []json.RawMessage{
		txPaddedRaw(t, "tx-padded-live", liveDesc, liveRaw),
		txPaddedRaw(t, "tx-padded-cnpj", cnpjDesc, cnpjRaw),
	}

	// The mapper alone: both columns of the row come back masked.
	row, ok, err := mapPluggyTransaction(raws[0], "acc-1", nil, txMappingRunAt)
	if err != nil || !ok {
		t.Fatalf("mapPluggyTransaction ok=%v err=%v, want a mapped row", ok, err)
	}
	wantLiveDesc := "12 34:56 " + padStars14 + " NOME SOBRENOME"
	wantLiveRaw := "PIX " + padStars14 + " ref " + padFormatS
	if row.Description != wantLiveDesc {
		t.Errorf("mapped description=%q, want %q", row.Description, wantLiveDesc)
	}
	if row.DescriptionRaw != wantLiveRaw {
		t.Errorf("mapped description_raw=%q, want %q", row.DescriptionRaw, wantLiveRaw)
	}

	// Through the upsert: both columns are stored masked, and the CNPJ-like
	// run is stored unchanged.
	svc := newTestService(t)
	skipped, err := upsertPluggyTransactions(context.Background(), svc.DB, "acc-1", raws, nil, txMappingRunAt)
	if err != nil {
		t.Fatalf("upsertPluggyTransactions: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("skipped=%d, want 0", skipped)
	}

	live := loadStoredTransaction(t, svc, "tx-padded-live")
	if live.Description != wantLiveDesc {
		t.Errorf("stored description=%q, want %q", live.Description, wantLiveDesc)
	}
	if live.DescriptionRaw != wantLiveRaw {
		t.Errorf("stored description_raw=%q, want %q", live.DescriptionRaw, wantLiveRaw)
	}

	cnpj := loadStoredTransaction(t, svc, "tx-padded-cnpj")
	if cnpj.Description != cnpjDesc {
		t.Errorf("stored CNPJ-like description=%q, want unchanged %q", cnpj.Description, cnpjDesc)
	}
	if cnpj.DescriptionRaw != cnpjRaw {
		t.Errorf("stored CNPJ-like description_raw=%q, want unchanged %q", cnpj.DescriptionRaw, cnpjRaw)
	}
}

// paddedRunRE finds maximal runs of ASCII digits. It is the oracle's view
// of "a run": independent of the byte scanner in maskPaddedCPFRuns.
var paddedRunRE = regexp.MustCompile(`[0-9]+`)

// oraclePaddedCPFRuns: every maximal digit run of exactly 14 digits starting
// with "000" becomes 14 asterisks, every other run is unchanged.
func oraclePaddedCPFRuns(s string) string {
	return paddedRunRE.ReplaceAllStringFunc(s, func(run string) string {
		if len(run) == 14 && strings.HasPrefix(run, "000") {
			return padStars14
		}
		return run
	})
}

func FuzzMaskPaddedCPFRuns(f *testing.F) {
	seeds := []string{
		"",
		padOwn,
		"12 34:56 " + padOwn + " NOME SOBRENOME",
		padOwn + " " + padThird,
		"1000111111111111",
		"0001111111111",
		"000111111111111",
		"11111111000111",
		"00111111111111",
		"PIX 00111111111111 fim",
		"11.111.111/0001-11",
		"5" + padOwn,
		padOwn + "9",
		padStars14 + "***.***.***-**",
		"Pagamento café ☕ " + padOwn + " fim 🎉",
		"111.111.111-11," + padOwn + ";22222222222",
		"00000000000000 000",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := maskPaddedCPFRuns(s)
		if want := oraclePaddedCPFRuns(s); got != want {
			t.Fatalf("maskPaddedCPFRuns(%q) = %q, oracle says %q", s, got, want)
		}
		if len(got) != len(s) {
			t.Fatalf("output length %d, input length %d (input %q)", len(got), len(s), s)
		}
		if twice := maskPaddedCPFRuns(got); twice != got {
			t.Fatalf("not idempotent: once %q, twice %q", got, twice)
		}
		// Bytes outside masked runs are unchanged; every byte of a masked
		// run is an asterisk.
		inMasked := make([]bool, len(s))
		for _, loc := range paddedRunRE.FindAllStringIndex(s, -1) {
			start, end := loc[0], loc[1]
			if end-start == 14 && strings.HasPrefix(s[start:end], "000") {
				for i := start; i < end; i++ {
					inMasked[i] = true
				}
			}
		}
		for i := 0; i < len(s); i++ {
			if inMasked[i] {
				if got[i] != '*' {
					t.Fatalf("byte %d of a padded run is %q, want '*' (input %q)", i, got[i], s)
				}
			} else if got[i] != s[i] {
				t.Fatalf("byte %d outside a padded run changed from %q to %q (input %q)", i, s[i], got[i], s)
			}
		}
	})
}
