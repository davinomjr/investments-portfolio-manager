package config

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

var fingerprintHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestFingerprintNilEqualsEmpty(t *testing.T) {
	nilCfg := CashflowConfig{}
	emptyCfg := CashflowConfig{
		SalaryISPBs:        []string{},
		ProviderCompanyIDs: []string{},
		ProviderISPBs:      []string{},
		MarketplaceISPBs:   []string{},
		ConnectedISPBs:     []string{},
	}
	if nilCfg.SourceFingerprint() != emptyCfg.SourceFingerprint() {
		t.Fatal("nil and empty source lists must hash the same")
	}
}

func TestFingerprintEachListAffectsHash(t *testing.T) {
	base := CashflowConfig{
		SalaryISPBs:        []string{"11111111"},
		ProviderCompanyIDs: []string{"22222222222222"},
		ProviderISPBs:      []string{"33333333"},
		MarketplaceISPBs:   []string{"44444444"},
		ConnectedISPBs:     []string{"55555555"},
	}
	baseHash := base.SourceFingerprint()

	tests := []struct {
		name string
		add  func(c *CashflowConfig)
	}{
		{"salary", func(c *CashflowConfig) { c.SalaryISPBs = append(c.SalaryISPBs, "66666666") }},
		{"provider company", func(c *CashflowConfig) { c.ProviderCompanyIDs = append(c.ProviderCompanyIDs, "77777777777777") }},
		{"provider ispb", func(c *CashflowConfig) { c.ProviderISPBs = append(c.ProviderISPBs, "88888888") }},
		{"marketplace", func(c *CashflowConfig) { c.MarketplaceISPBs = append(c.MarketplaceISPBs, "99999999") }},
		{"connected", func(c *CashflowConfig) { c.ConnectedISPBs = append(c.ConnectedISPBs, "10101010") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			cfg.SalaryISPBs = slices.Clone(base.SalaryISPBs)
			cfg.ProviderCompanyIDs = slices.Clone(base.ProviderCompanyIDs)
			cfg.ProviderISPBs = slices.Clone(base.ProviderISPBs)
			cfg.MarketplaceISPBs = slices.Clone(base.MarketplaceISPBs)
			cfg.ConnectedISPBs = slices.Clone(base.ConnectedISPBs)
			tt.add(&cfg)
			if cfg.SourceFingerprint() == baseHash {
				t.Fatalf("adding an entry to %s list did not change the hash", tt.name)
			}
		})
	}
}

func TestFingerprintOrderIndependent(t *testing.T) {
	a := CashflowConfig{SalaryISPBs: []string{"11111111", "22222222", "33333333"}}
	b := CashflowConfig{SalaryISPBs: []string{"33333333", "11111111", "22222222"}}
	if a.SourceFingerprint() != b.SourceFingerprint() {
		t.Fatal("entry order must not change the hash")
	}
}

func TestFingerprintDuplicatesIgnored(t *testing.T) {
	a := CashflowConfig{ConnectedISPBs: []string{"11111111", "22222222"}}
	b := CashflowConfig{ConnectedISPBs: []string{"11111111", "22222222", "11111111", "22222222", "11111111"}}
	if a.SourceFingerprint() != b.SourceFingerprint() {
		t.Fatal("duplicate entries must not change the hash")
	}
}

func TestFingerprintMoveBetweenListsChangesHash(t *testing.T) {
	salary := CashflowConfig{
		SalaryISPBs:      []string{"11111111"},
		MarketplaceISPBs: nil,
	}
	marketplace := CashflowConfig{
		SalaryISPBs:      nil,
		MarketplaceISPBs: []string{"11111111"},
	}
	if salary.SourceFingerprint() == marketplace.SourceFingerprint() {
		t.Fatal("moving an identical entry between lists must change the hash")
	}
}

func TestFingerprintIgnoresNonSourceFields(t *testing.T) {
	base := CashflowConfig{SalaryISPBs: []string{"11111111"}}
	baseHash := base.SourceFingerprint()

	tickers := base
	tickers.LiquidityTickers = []string{"ABCD4"}
	if tickers.SourceFingerprint() != baseHash {
		t.Fatal("LiquidityTickers must not change the hash")
	}

	markers := base
	markers.LiquidityMarkers = []string{"marker"}
	if markers.SourceFingerprint() != baseHash {
		t.Fatal("LiquidityMarkers must not change the hash")
	}

	reserve := base
	cents := int64(12345)
	reserve.ReserveCents = &cents
	if reserve.SourceFingerprint() != baseHash {
		t.Fatal("ReserveCents must not change the hash")
	}
}

func TestFingerprintShapeAndNoLeak(t *testing.T) {
	entries := []string{"5550123456", "7770987654", "4443210987", "8880246813", "1239876543"}
	cfg := CashflowConfig{
		SalaryISPBs:        entries[:1],
		ProviderCompanyIDs: entries[1:2],
		ProviderISPBs:      entries[2:3],
		MarketplaceISPBs:   entries[3:4],
		ConnectedISPBs:     entries[4:5],
	}
	got := cfg.SourceFingerprint()
	if !fingerprintHex.MatchString(got) {
		t.Fatalf("fingerprint %q is not 64 lowercase hex chars", got)
	}
	for _, e := range entries {
		if strings.Contains(got, e) {
			t.Fatalf("fingerprint contains an entry value")
		}
	}
}

// goldenFingerprintConfig fixes every source list and the unrelated fields; changing the encoding changes its digest.
func goldenFingerprintConfig() CashflowConfig {
	cents := int64(12345)
	return CashflowConfig{
		SalaryISPBs:        []string{"77700001"},
		ProviderCompanyIDs: []string{"99888777000166"},
		ProviderISPBs:      []string{"12345678", "87654321"},
		MarketplaceISPBs:   []string{"55500011"},
		ConnectedISPBs:     []string{"31415926"},
		LiquidityTickers:   []string{"ABCD4"},
		LiquidityMarkers:   []string{"marker"},
		ReserveCents:       &cents,
	}
}

func TestFingerprintGolden(t *testing.T) {
	const want = "48b4c168e95976e5e005284df527b0fc66fd6bc937a5f0834a423fa21cc3405d"
	if got := goldenFingerprintConfig().SourceFingerprint(); got != want {
		t.Fatalf("golden fingerprint changed: got %s, want %s", got, want)
	}
}

func TestFingerprintDoesNotMutateInputs(t *testing.T) {
	cfg := CashflowConfig{
		SalaryISPBs:        []string{"55555555", "11111111", "55555555"},
		ProviderCompanyIDs: []string{"99999999999999", "00000000000000", "99999999999999"},
		ProviderISPBs:      []string{"33333333", "22222222"},
		MarketplaceISPBs:   []string{"66666666", "44444444", "44444444"},
		ConnectedISPBs:     []string{"88888888", "77777777"},
	}
	lists := []*[]string{&cfg.SalaryISPBs, &cfg.ProviderCompanyIDs, &cfg.ProviderISPBs, &cfg.MarketplaceISPBs, &cfg.ConnectedISPBs}
	originals := make([][]string, len(lists))
	for i, l := range lists {
		originals[i] = slices.Clone(*l)
	}
	cfg.SourceFingerprint()
	for i, l := range lists {
		if !slices.Equal(*l, originals[i]) {
			t.Fatalf("list %d was modified: got %v, want %v", i, *l, originals[i])
		}
	}
}

func TestFingerprintSeparatorInsideEntry(t *testing.T) {
	joined := CashflowConfig{SalaryISPBs: []string{"a,b"}}
	split := CashflowConfig{SalaryISPBs: []string{"a", "b"}}
	if joined.SourceFingerprint() == split.SourceFingerprint() {
		t.Fatal(`["a,b"] and ["a","b"] in the same list must hash differently`)
	}
}

func FuzzFingerprintDistinguishesLists(f *testing.F) {
	f.Add("11111111", "22222222")
	f.Add("a,b", "c")
	f.Add("x|y", "")
	f.Fuzz(func(t *testing.T, x, y string) {
		a := CashflowConfig{SalaryISPBs: []string{x}, ConnectedISPBs: []string{y}}
		b := CashflowConfig{ConnectedISPBs: []string{x, y}}
		if x == y {
			return
		}
		if a.SourceFingerprint() == b.SourceFingerprint() {
			t.Fatalf("hash collision between distinct source layouts")
		}
	})
}

func FuzzFingerprintQuotesSeparators(f *testing.F) {
	f.Add("a", "b")
	f.Add("a,b", "c")
	f.Add("x|y", "z")
	f.Fuzz(func(t *testing.T, x, y string) {
		joined := CashflowConfig{SalaryISPBs: []string{x + "," + y}}
		split := CashflowConfig{SalaryISPBs: []string{x, y}}
		if joined.SourceFingerprint() == split.SourceFingerprint() {
			t.Fatalf("separator inside an entry collided with two entries in one list")
		}
	})
}
