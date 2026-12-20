package services

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// Fake values only. They are shared so later tests can build fake Pluggy
// payloads from the same strings the needles look for.
const (
	fakeCompanyDigits    = "99888777000166"
	fakeCompanyFormatted = "99.888.777/0001-66"
)

var fakeISPBs = []string{"77700001", "77700002", "77700003", "77700004", "77700009"}

// cashflowPrivacyNeedles returns the company and ISPB detectors. Company
// numbers match as literals. ISPBs match only as a bare 8-digit run, so
// dates and ids cannot trigger them. There is no generic 8- or 14-digit detector.
func cashflowPrivacyNeedles() []piiNeedle {
	return append(cashflowCompanyNeedles(), cashflowISPBNeedles()...)
}

func cashflowCompanyNeedles() []piiNeedle {
	return []piiNeedle{
		{label: "company digits", match: literalNeedle(fakeCompanyDigits)},
		{label: "company formatted", match: literalNeedle(fakeCompanyFormatted)},
	}
}

func cashflowISPBNeedles() []piiNeedle {
	needles := make([]piiNeedle, 0, len(fakeISPBs))
	for i, ispb := range fakeISPBs {
		run := regexp.MustCompile(`(?:^|\D)` + regexp.QuoteMeta(ispb) + `(?:\D|$)`)
		needles = append(needles, piiNeedle{label: fmt.Sprintf("ispb%d", i+1), match: run.MatchString})
	}
	return needles
}

func TestCashflowPrivacyNeedlesFindPlantedValues(t *testing.T) {
	needles := cashflowPrivacyNeedles()
	planted := append([]string{fakeCompanyDigits, fakeCompanyFormatted}, fakeISPBs...)
	if len(needles) != len(planted) {
		t.Fatalf("got %d needles, want %d (one per planted value)", len(needles), len(planted))
	}

	samples := map[string]func(value string) string{
		"json": func(value string) string {
			return fmt.Sprintf(`{"payer":{"document":"%s","ispb":"x"},"note":"ok"}`, value)
		},
		"log": func(value string) string {
			return fmt.Sprintf("2026-12-20T03:00:00Z level=info msg=row value=%s done", value)
		},
	}

	for i, needle := range needles {
		for name, sample := range samples {
			text := sample(planted[i])
			if !needle.match(text) {
				t.Errorf("needle %q missed its planted value in %s text", needle.label, name)
			}
		}
	}
}

func TestCashflowPrivacyNeedlesIgnoreNeighbouringDigits(t *testing.T) {
	ispbNeedles := cashflowISPBNeedles()
	texts := []string{
		"177700001",
		"777000011",
		"7770000100",
		"1777000010",
		"877700001x7",
	}
	for _, text := range texts {
		for _, needle := range ispbNeedles {
			if needle.match(text) {
				t.Errorf("needle %q matched neighbouring digits in %q", needle.label, text)
			}
		}
	}
}

func TestCashflowPrivacyNeedlesDoNotMatchKnownNonSecrets(t *testing.T) {
	needles := cashflowPrivacyNeedles()

	repoFile := func(rel string) string {
		_, thisFile, _, ok := runtime.Caller(0)
		if !ok {
			t.Fatal("runtime.Caller failed")
		}
		data, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		return string(data)
	}

	corpora := map[string]string{
		"cashflow seed":       repoFile("../db/cashflow_seed.json"),
		"taxonomy fixture":    repoFile("../db/testdata/pluggy_categories.json"),
		"date and time":       strings.Join([]string{"2026-12-20", "20261220", "2026-12-20T03:00:00.000Z", "1766200000"}, "\n"),
		"pluggy category ids": strings.Join([]string{"05100000", "200100000"}, "\n"),
	}

	for corpusName, text := range corpora {
		for _, needle := range needles {
			if needle.match(text) {
				t.Errorf("needle %q matched %s", needle.label, corpusName)
			}
		}
	}
}
