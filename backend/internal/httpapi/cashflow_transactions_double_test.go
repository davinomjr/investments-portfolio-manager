package httpapi

import (
	"net/url"
	"testing"
)

func TestParseCashflowTransactionFilterDoubleCount(t *testing.T) {
	cases := []struct {
		query  string
		want   bool
		detail string
	}{
		{query: "double_count=1", want: true},
		{query: "", want: false},
		{query: "double_count=", detail: "invalid double_count"},
		{query: "double_count=0", detail: "invalid double_count"},
		{query: "double_count=true", detail: "invalid double_count"},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			q, err := url.ParseQuery(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			f, bad := parseCashflowTransactionFilter(q)
			if bad != tc.detail {
				t.Fatalf("detail = %q, want %q", bad, tc.detail)
			}
			if tc.detail == "" && f.DoubleCount != tc.want {
				t.Fatalf("DoubleCount = %v, want %v", f.DoubleCount, tc.want)
			}
		})
	}
}
