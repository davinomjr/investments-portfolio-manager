package cashflowfake

// envCashflowRules is the variable the API reads the description rules from.
const envCashflowRules = "CASHFLOW_RULES"

// rulesJSON holds the rules of the rules scenario, one line so the printed
// NAME=value line can be exported as it is. The matches are the fake markers
// of the review rows: the subscription card debit goes to Subscriptions, the
// bill debit becomes a card payment, and the last rule matches nothing.
const rulesJSON = `[` +
	`{"id":"subscriptions","match":"FAKE SUBSCRIPTION MARKER","account_type":"CREDIT","direction":"debit","category":"Subscriptions"},` +
	`{"id":"bill_debit","match":"FAKE BILL PAYMENT MARKER","account_type":"BANK","direction":"debit","class":"card_payment"},` +
	`{"id":"no_match","match":"FAKE UNUSED MARKER","account_type":"BANK","class":"spending"}` +
	`]`

// ScenarioEnv returns the settings the API needs for scenario s beyond the
// build's own. Only the rules scenario adds one.
func ScenarioEnv(s Scenario) []EnvVar {
	if s != ScenarioRules {
		return nil
	}
	return []EnvVar{{Name: envCashflowRules, Value: rulesJSON}}
}
