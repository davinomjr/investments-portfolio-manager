package services

import (
	"context"
	"testing"
)

type fxFetch struct {
	from  string
	rates []fxRate
}

func TestFxRateLookup(t *testing.T) {
	friday := fxRate{Date: "2026-12-18", Buy: "5.68010"}
	monday := fxRate{Date: "2026-12-21", Buy: "5.67530"}
	tests := []struct {
		name    string
		fetches []fxFetch
		day     string
		want    fxLookup
		wantOK  bool
	}{
		{
			name:    "rate on the day is final",
			fetches: []fxFetch{{from: "2026-12-18", rates: []fxRate{friday}}},
			day:     "2026-12-18",
			want:    fxLookup{Buy: "5.68010", Date: "2026-12-18", Final: true},
			wantOK:  true,
		},
		{
			name:    "saturday uses friday and stays provisional until monday is stored",
			fetches: []fxFetch{{from: "2026-12-12", rates: []fxRate{friday}}},
			day:     "2026-12-19",
			want:    fxLookup{Buy: "5.68010", Date: "2026-12-18", Final: false},
			wantOK:  true,
		},
		{
			name: "saturday becomes final once a later rate is stored",
			fetches: []fxFetch{
				{from: "2026-12-12", rates: []fxRate{friday}},
				{from: "2026-12-19", rates: []fxRate{monday}},
			},
			day:    "2026-12-19",
			want:   fxLookup{Buy: "5.68010", Date: "2026-12-18", Final: true},
			wantOK: true,
		},
		{
			name: "holiday uses the last rate before it",
			fetches: []fxFetch{{from: "2026-12-22", rates: []fxRate{
				{Date: "2026-12-24", Buy: "5.60000"},
			}}},
			day:    "2026-12-25",
			want:   fxLookup{Buy: "5.60000", Date: "2026-12-24", Final: false},
			wantOK: true,
		},
		{
			name:    "rate exactly seven days before is used",
			fetches: []fxFetch{{from: "2026-12-10", rates: []fxRate{{Date: "2026-12-17", Buy: "5.1"}}}},
			day:     "2026-12-24",
			want:    fxLookup{Buy: "5.1", Date: "2026-12-17", Final: false},
			wantOK:  true,
		},
		{
			name:    "rate eight days before is not used",
			fetches: []fxFetch{{from: "2026-12-10", rates: []fxRate{{Date: "2026-12-16", Buy: "5.1"}}}},
			day:     "2026-12-24",
			wantOK:  false,
		},
		{
			name:    "nothing stored",
			fetches: nil,
			day:     "2026-12-24",
			wantOK:  false,
		},
		{
			name:    "stored decimal text is returned exactly",
			fetches: []fxFetch{{from: "2026-12-18", rates: []fxRate{{Date: "2026-12-18", Buy: "5.60000"}}}},
			day:     "2026-12-18",
			want:    fxLookup{Buy: "5.60000", Date: "2026-12-18", Final: true},
			wantOK:  true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestService(t)
			ctx := context.Background()
			for _, f := range tc.fetches {
				if err := s.storeFxRates(ctx, "USD", f.from, f.rates); err != nil {
					t.Fatalf("store: %v", err)
				}
			}
			got, ok, err := fxRateFor(ctx, s.DB, "USD", tc.day)
			if err != nil {
				t.Fatalf("lookup: %v", err)
			}
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if ok && got != tc.want {
				t.Fatalf("lookup = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestFxCoverageAndStore(t *testing.T) {
	tests := []struct {
		name        string
		fetches     []fxFetch
		wantCovered bool
		wantFirst   string
		wantLast    string
		wantBuy     map[string]string
	}{
		{
			name:        "empty reply changes no coverage",
			fetches:     []fxFetch{{from: "2026-12-05", rates: nil}},
			wantCovered: false,
		},
		{
			name:        "last covered is the newest rate returned, not the day asked",
			fetches:     []fxFetch{{from: "2026-12-01", rates: []fxRate{{Date: "2026-12-22", Buy: "5.1"}, {Date: "2026-12-23", Buy: "5.2"}}}},
			wantCovered: true,
			wantFirst:   "2026-12-01",
			wantLast:    "2026-12-23",
		},
		{
			name: "refetch keeps the stored rate and the coverage",
			fetches: []fxFetch{
				{from: "2026-12-18", rates: []fxRate{{Date: "2026-12-18", Buy: "5.68010"}}},
				{from: "2026-12-18", rates: []fxRate{{Date: "2026-12-18", Buy: "9.99999"}}},
			},
			wantCovered: true,
			wantFirst:   "2026-12-18",
			wantLast:    "2026-12-18",
			wantBuy:     map[string]string{"2026-12-18": "5.68010"},
		},
		{
			name: "backwards extension moves the first day and leaves the last day",
			fetches: []fxFetch{
				{from: "2026-12-10", rates: []fxRate{{Date: "2026-12-10", Buy: "5.1"}, {Date: "2026-12-20", Buy: "5.2"}}},
				{from: "2026-12-01", rates: []fxRate{{Date: "2026-12-01", Buy: "5.0"}, {Date: "2026-12-05", Buy: "5.05"}, {Date: "2026-12-20", Buy: "5.2"}}},
			},
			wantCovered: true,
			wantFirst:   "2026-12-01",
			wantLast:    "2026-12-20",
		},
		{
			name: "forward fetch after an empty reply keeps the first day",
			fetches: []fxFetch{
				{from: "2026-12-01", rates: []fxRate{{Date: "2026-12-02", Buy: "5.1"}}},
				{from: "2026-12-03", rates: nil},
			},
			wantCovered: true,
			wantFirst:   "2026-12-01",
			wantLast:    "2026-12-02",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestService(t)
			ctx := context.Background()
			for _, f := range tc.fetches {
				if err := s.storeFxRates(ctx, "USD", f.from, f.rates); err != nil {
					t.Fatalf("store: %v", err)
				}
			}
			cov, ok, err := readFxCoverage(ctx, s.DB, "USD")
			if err != nil {
				t.Fatalf("coverage: %v", err)
			}
			if ok != tc.wantCovered {
				t.Fatalf("covered = %v, want %v", ok, tc.wantCovered)
			}
			if ok && (cov.FirstDay != tc.wantFirst || cov.LastDay != tc.wantLast) {
				t.Fatalf("coverage = %+v, want first %s last %s", cov, tc.wantFirst, tc.wantLast)
			}
			for day, want := range tc.wantBuy {
				got, found, err := fxRateFor(ctx, s.DB, "USD", day)
				if err != nil || !found || got.Buy != want {
					t.Fatalf("rate %s = %+v (found %v, err %v), want %s", day, got, found, err, want)
				}
			}
		})
	}
}

func TestFxStoreRefusesInvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		from  string
		rates []fxRate
	}{
		{name: "exponent", from: "2026-12-01", rates: []fxRate{{Date: "2026-12-01", Buy: "5e0"}}},
		{name: "negative", from: "2026-12-01", rates: []fxRate{{Date: "2026-12-01", Buy: "-5.1"}}},
		{name: "zero", from: "2026-12-01", rates: []fxRate{{Date: "2026-12-01", Buy: "0.00"}}},
		{name: "empty buy", from: "2026-12-01", rates: []fxRate{{Date: "2026-12-01", Buy: ""}}},
		{name: "comma decimal", from: "2026-12-01", rates: []fxRate{{Date: "2026-12-01", Buy: "5,1"}}},
		{name: "bad rate date", from: "2026-12-01", rates: []fxRate{{Date: "2026-12-1", Buy: "5.1"}}},
		{name: "bad requested day", from: "01-12-2026", rates: []fxRate{{Date: "2026-12-01", Buy: "5.1"}}},
		{name: "one bad rate of two", from: "2026-12-01", rates: []fxRate{
			{Date: "2026-12-01", Buy: "5.1"},
			{Date: "2026-12-02", Buy: "x"},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestService(t)
			ctx := context.Background()
			if err := s.storeFxRates(ctx, "USD", tc.from, tc.rates); err == nil {
				t.Fatal("store accepted an invalid value")
			}
			if _, ok, _ := readFxCoverage(ctx, s.DB, "USD"); ok {
				t.Fatal("coverage written for a refused reply")
			}
			var n int
			if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM fx_rates`).Scan(&n); err != nil || n != 0 {
				t.Fatalf("rates stored for a refused reply: %d (err %v)", n, err)
			}
		})
	}
}
