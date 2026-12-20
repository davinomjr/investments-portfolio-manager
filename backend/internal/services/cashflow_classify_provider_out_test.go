package services

import (
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// A provider_out bank row is a move whatever its category, marker or ownership flags.
// Measured on the full enumeration: 254,592 bank rows reach the rule and 42,432 of them have a marker in the description.
const (
	cfPropFloorProviderOut       = 125000
	cfPropFloorProviderOutMarker = 21000
)

// cfPropProviderOutSub is the investment sub a non-liquidity investment_move row gets for the same sign.
func cfPropProviderOutSub(cents int64) string {
	if cents < 0 {
		return "investment_in"
	}
	return "investment_out"
}

func TestCfPropProviderOutIsMove(t *testing.T) {
	var checked, markerRows int
	var failures int
	cfPropForEach(func(c cfPropCase) {
		if c.In.AccountType != "BANK" || cfPropCommittedRow(c.In) {
			return
		}
		if _, set := cfPropKind(c.In); set {
			return
		}
		in := c.In
		in.Row.SourceClass = "provider_out"
		in.Row.Type = "DEBIT"
		checked++
		marker := c.MarkerInDescription && cfPropRealMarker(in.Markers)
		if marker {
			markerRows++
		}
		res := classifyCashflow(in)
		want := cfPropProviderOutSub(cfPropExpectedCents(in))
		if res.Bucket != bucketMove || res.Sub != want || res.ReviewReason != "" || strings.HasPrefix(res.Sub, "liquidity_") {
			failures++
			if failures <= 5 {
				t.Errorf("provider_out is a move: %s: bucket %q sub %q review %q: want bucket %q sub %q review \"\"",
					cfPropDescribe(cfPropCase{In: in, ClassName: c.ClassName, MarkerInDescription: c.MarkerInDescription}),
					res.Bucket, res.Sub, res.ReviewReason, bucketMove, want)
			}
		}
	})
	t.Logf("provider_out checked %d cases, %d with a marker in the description", checked, markerRows)
	if failures > 0 {
		t.Fatalf("provider_out: %d failing cases", failures)
	}
	if checked < cfPropFloorProviderOut {
		t.Fatalf("provider_out: checked %d cases, want at least %d", checked, cfPropFloorProviderOut)
	}
	if markerRows < cfPropFloorProviderOutMarker {
		t.Fatalf("provider_out marker rows: checked %d, want at least %d", markerRows, cfPropFloorProviderOutMarker)
	}
}

func TestProviderOutMarkerDoesNotMakeLiquidity(t *testing.T) {
	in := cashflowInput{
		Row: cashflowRow{
			ID:               "provider-out-marker",
			AccountID:        "provider-out-account",
			Date:             "2026-12-10",
			Description:      testfixture.Description("Aplicação Liquidez"),
			Type:             "DEBIT",
			Status:           "POSTED",
			PluggyCategoryID: cfPropID("investment_move"),
			SourceClass:      "provider_out",
			Amount:           -250.00,
		},
		AccountType: "BANK",
		Classes:     cfPropClasses(),
		Markers:     []string{cfPropMarker},
		Today:       cfPropToday,
	}
	res := classifyCashflow(in)
	if res.Bucket != bucketMove || res.Sub != "investment_in" || res.ReviewReason != "" {
		t.Fatalf("provider_out with marker: bucket %q sub %q review %q, want move investment_in with no review",
			res.Bucket, res.Sub, res.ReviewReason)
	}
}

func TestProviderOutUnmappedIDIsMove(t *testing.T) {
	in := cashflowInput{
		Row: cashflowRow{
			ID:               "provider-out-unmapped",
			AccountID:        "provider-out-account",
			Date:             "2026-12-10",
			Description:      testfixture.Description("Transferencia enviada"),
			Type:             "DEBIT",
			Status:           "POSTED",
			PluggyCategoryID: cfPropUnknownID,
			SourceClass:      "provider_out",
			Amount:           -80.00,
		},
		AccountType: "BANK",
		Classes:     cfPropClasses(),
		Today:       cfPropToday,
	}
	res := classifyCashflow(in)
	if res.Bucket != bucketMove || res.Sub != "investment_in" || res.ReviewReason != "" || res.Category == "Uncategorized" {
		t.Fatalf("provider_out with unmapped id: bucket %q sub %q category %q review %q, want move investment_in, not Uncategorized, no review",
			res.Bucket, res.Sub, res.Category, res.ReviewReason)
	}
}
