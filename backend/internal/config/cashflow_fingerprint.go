package config

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
)

// SourceFingerprint digests the source lists in a fixed order. Entries are quoted so a separator inside a value cannot
// shift an entry into another list. Only the digest leaves this function, never the values.
func (c CashflowConfig) SourceFingerprint() string {
	h := sha256.New()
	for _, list := range [][]string{
		c.SalaryISPBs,
		c.ProviderCompanyIDs,
		c.ProviderISPBs,
		c.MarketplaceISPBs,
		c.ConnectedISPBs,
	} {
		h.Write([]byte(canonicalSection(list)))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// canonicalSection sorts and de-duplicates a copy of list, so nil and empty lists produce the same section.
func canonicalSection(list []string) string {
	sorted := slices.Clone(list)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	quoted := make([]string, len(sorted))
	for i, v := range sorted {
		quoted[i] = strconv.Quote(v)
	}
	return strings.Join(quoted, ",") + "|"
}
