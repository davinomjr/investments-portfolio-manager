package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// A provider_out bank row is a move whatever its category, marker or ownership flags.
// Measured on the full enumeration: 254,592 bank rows are visited and 42,432 of them have a marker in the description.
// The visits include duplicates, because the property overwrites SourceClass and Type: 42,432 of the visits are distinct inputs.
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
	var checked, markerRows, distinct int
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
		if c.In.Row.SourceClass == "" {
			distinct++
		}
		marker := c.MarkerInDescription && cfPropRealMarker(in.Markers)
		if marker {
			markerRows++
		}
		res := classifyCashflow(in)
		want := cfPropProviderOutSub(cfPropExpectedCents(in))
		if res.Bucket != bucketMove || res.Sub != want || res.ReviewReason != "" || res.Category != "" {
			failures++
			if failures <= 5 {
				t.Errorf("provider_out is a move: %s: bucket %q sub %q review %q: want bucket %q sub %q review \"\"",
					cfPropDescribe(cfPropCase{In: in, ClassName: c.ClassName, MarkerInDescription: c.MarkerInDescription}),
					res.Bucket, res.Sub, res.ReviewReason, bucketMove, want)
			}
		}
	})
	t.Logf("provider_out checked %d cases (%d distinct inputs), %d with a marker in the description", checked, distinct, markerRows)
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

// A stale provider_out source on a bank credit is not an investment move; the row takes the ordinary path.
func TestProviderOutCreditIsNotMove(t *testing.T) {
	cases := []struct {
		name string
		id   string
		want cashflowBucket
	}{
		{name: "spending class", id: cfPropID("spending"), want: bucketSpending},
		{name: "unmapped id", id: cfPropUnknownID, want: bucketSpending},
		{name: "empty id", id: "", want: bucketSpending},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := cashflowInput{
				Row: cashflowRow{
					ID:               "provider-out-credit",
					AccountID:        "provider-out-account",
					Date:             "2026-12-10",
					Description:      testfixture.Description("Transferencia recebida"),
					Type:             "CREDIT",
					Status:           "POSTED",
					PluggyCategoryID: tc.id,
					SourceClass:      "provider_out",
					Amount:           80.00,
				},
				AccountType: "BANK",
				Classes:     cfPropClasses(),
				Today:       cfPropToday,
			}
			res := classifyCashflow(in)
			if res.Bucket != tc.want || res.Sub != "" {
				t.Fatalf("provider_out credit: bucket %q sub %q, want bucket %q with no sub",
					res.Bucket, res.Sub, tc.want)
			}
		})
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
