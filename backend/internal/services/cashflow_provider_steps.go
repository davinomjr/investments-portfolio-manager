package services

// cashflowProviderSteps classifies a row of the active provider item. Steps 1 to 5 are fixed. Only step 6 may take a
// description rule; every other row is not counted. ok is false only when a rule decides the row; the caller then
// applies it. Committed rows and kind overrides never reach this function.
func cashflowProviderSteps(in cashflowInput) (cashflowResult, bool) {
	res := cashflowProviderBase(in)
	if fixed, ok := cashflowProviderFixed(in, res); ok {
		return fixed, true
	}
	if cashflowProviderRuleTarget(in) {
		if _, ok := cashflowRuleFor(in); ok {
			return res, false
		}
	}
	res.Bucket, res.Category, res.ReviewReason = bucketNotCounted, categoryUncategorized, reasonForeignAccount
	return res, true
}

// cashflowProviderBase is the row's amount, sign and effective month before any step decides its bucket.
func cashflowProviderBase(in cashflowInput) cashflowResult {
	cents, _ := cashflowReaisCents(in.AccountCurrency, in.Row)
	if in.AccountType == accountTypeCredit {
		cents = -cents
	}
	month, date := cashflowEffectiveDate(in.Row.Date, cashflowMonthOffset(in.Override))
	return cashflowResult{EffectiveMonth: month, EffectiveDate: date, Cents: cents}
}

// cashflowProviderFixed decides a provider row by steps 1 to 5. ok is false for a step 6 or 7 row, which a rule may take.
// A provider account that is not a bank account has no sign convention the steps can rely on, so it is step 7.
func cashflowProviderFixed(in cashflowInput, res cashflowResult) (cashflowResult, bool) {
	ownTransfer := func() (cashflowResult, bool) {
		res.Bucket, res.Sub = bucketMove, subOwnTransfer
		return res, true
	}
	if in.AccountType != accountTypeBank {
		return res, false
	}
	switch {
	case in.AccountCurrency == defaultCurrency: // step 1
		return ownTransfer()
	case in.AccountCurrency == "": // unknown currency: step 7, never taken for reais
		return res, false
	case in.Row.Currency == defaultCurrency: // step 2: converted money sent to Brazil
		return ownTransfer()
	}
	if in.AccountCurrency != fxDollarCurrency || in.Row.Currency != fxDollarCurrency {
		return res, false
	}
	if !providerSignMatches(in.Row) { // step 3
		res.Bucket, res.Category, res.ReviewReason = bucketNotCounted, categoryUncategorized, reasonForeignAccount
		return res, true
	}
	if providerRSURow(in.AccountCurrency, in.Row.Currency, in.Row.Type, in.Row.Description, in.ProviderRSU) { // step 4
		res.Bucket, res.Category = bucketIncome, "RSU"
		if in.Override != nil && in.IncomeCategories[in.Override.Category] {
			res.Category = in.Override.Category
		}
		return res, true
	}
	if providerBrokerRow(in.AccountCurrency, in.Row.Currency, in.Row.Description, in.ProviderBroker) { // step 5
		res.Bucket = bucketMove
		res.Sub = subInvestmentIn
		if in.Row.Type == txTypeCredit {
			res.Sub = subInvestmentOut
		}
		return res, true
	}
	return res, false
}

// cashflowProviderRuleTarget is the one provider row a description rule may decide: a dollar row of a dollar bank
// account that steps 1 to 5 did not take. A row of any other account or currency has no sign convention a rule can rely on.
func cashflowProviderRuleTarget(in cashflowInput) bool {
	return in.Provider && in.AccountType == accountTypeBank && in.AccountCurrency == fxDollarCurrency && in.Row.Currency == fxDollarCurrency
}

// cashflowProviderFixedRow is a provider row that steps 1 to 5 classify. No rule may change it.
func cashflowProviderFixedRow(in cashflowInput) bool {
	if !in.Provider {
		return false
	}
	_, fixed := cashflowProviderFixed(in, cashflowResult{})
	return fixed
}

// cashflowRuleBarred is a row no description rule may decide: a provider row of steps 1 to 5, any other provider row
// outside step 6, or a provider-side bank row. The classifier, the form, the preview, the counts and the facts all read it.
func cashflowRuleBarred(in cashflowInput) bool {
	return cashflowProviderFixedRow(in) || (in.Provider && !cashflowProviderRuleTarget(in)) || cashflowProviderSideRow(in)
}

// cashflowProviderSideRow is a bank row that the active provider item turns into an own transfer: a provider credit
// or a debit to the provider. A category on it has no meaning, so it never queues the row.
func cashflowProviderSideRow(in cashflowInput) bool {
	if !in.ProviderActive || in.AccountType != accountTypeBank {
		return false
	}
	return (in.Row.Type == txTypeCredit && in.Row.SourceClass == sourceRSU) ||
		(in.Row.Type == txTypeDebit && in.Row.SourceClass == sourceProviderOut)
}

// providerSignMatches reports whether a stored amount has the sign its type implies: a credit is positive, a debit negative.
// A zero amount matches neither, so it is never counted as income or as an investment.
func providerSignMatches(row cashflowRow) bool {
	switch row.Type {
	case txTypeCredit:
		return row.Amount > 0
	case txTypeDebit:
		return row.Amount < 0
	}
	return false
}
