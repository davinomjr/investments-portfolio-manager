package services

// cashflowProviderSteps classifies a row of the active provider item by steps 1 to 5 and 7. ok is false
// only for a step 6 row that a description rule matches; the caller then applies that rule. Committed rows and kind
// overrides never reach this function.
func cashflowProviderSteps(in cashflowInput) (cashflowResult, bool) {
	cents, _ := cashflowReaisCents(in.AccountCurrency, in.Row)
	if in.AccountType == accountTypeCredit {
		cents = -cents
	}
	month, date := cashflowEffectiveDate(in.Row.Date, cashflowMonthOffset(in.Override))
	res := cashflowResult{EffectiveMonth: month, EffectiveDate: date, Cents: cents}
	foreign := func() (cashflowResult, bool) {
		res.Bucket, res.Category, res.ReviewReason = bucketNotCounted, categoryUncategorized, reasonForeignAccount
		return res, true
	}
	ownTransfer := func() (cashflowResult, bool) {
		res.Bucket, res.Sub = bucketMove, subOwnTransfer
		return res, true
	}

	// A provider account that is not a bank account has no sign convention the steps can rely on.
	if in.AccountType != accountTypeBank {
		return foreign()
	}
	switch {
	case in.AccountCurrency == defaultCurrency: // step 1
		return ownTransfer()
	case in.AccountCurrency == "": // unknown currency: never taken for reais
		return foreign()
	case in.Row.Currency == defaultCurrency: // step 2: converted money sent to Brazil
		return ownTransfer()
	}
	if in.AccountCurrency != fxDollarCurrency || in.Row.Currency != fxDollarCurrency {
		return foreign()
	}
	if !providerSignMatches(in.Row) { // step 3
		return foreign()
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
	// Step 6 is the only step a description rule may decide.
	if _, ok := cashflowRuleFor(in); ok {
		return res, false
	}
	return foreign()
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
