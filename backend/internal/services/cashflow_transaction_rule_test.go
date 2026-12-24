package services

import "testing"

func TestCashflowTransactionViewRuleFields(t *testing.T) {
	tests := []struct {
		name      string
		res       cashflowResult
		wantID    string
		wantMatch string
	}{
		{name: "no rule", res: cashflowResult{}},
		{name: "rule decided", res: cashflowResult{RuleID: "fake_rule", RuleMatch: "FAKE SHOP TEXT"}, wantID: "fake_rule", wantMatch: "FAKE SHOP TEXT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			view := cashflowTransactionView(cashflowClassified{Result: tt.res}, cashflowAccount{})
			if tt.wantID == "" {
				if view.RuleID != nil || view.RuleMatch != nil {
					t.Fatalf("rule fields = %v, %v; want nil", view.RuleID, view.RuleMatch)
				}
				return
			}
			if view.RuleID == nil || *view.RuleID != tt.wantID {
				t.Fatalf("rule_id = %v, want %q", view.RuleID, tt.wantID)
			}
			if view.RuleMatch == nil || *view.RuleMatch != tt.wantMatch {
				t.Fatalf("rule_match = %v, want %q", view.RuleMatch, tt.wantMatch)
			}
		})
	}
}
