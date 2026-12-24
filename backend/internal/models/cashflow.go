package models

// Every money field is integer centavos and ends in _cents. Nullable values are pointers,
// so they marshal as JSON null instead of being left out.

type CashflowDelta struct {
	Flag  string   `json:"flag"`
	IsNew bool     `json:"is_new"`
	Pct   *float64 `json:"pct"`
}

type CashflowCard struct {
	CurrentCents int64         `json:"current_cents"`
	UsualCents   *int64        `json:"usual_cents"`
	Delta        CashflowDelta `json:"delta"`
}

type CashflowThisMonthCategory struct {
	Category     string        `json:"category"`
	CurrentCents int64         `json:"current_cents"`
	UsualCents   *int64        `json:"usual_cents"`
	Delta        CashflowDelta `json:"delta"`
}

type CashflowThisMonth struct {
	Day         int          `json:"day"`
	Month       string       `json:"month"`
	MonthsUsed  int          `json:"months_used"`
	Income      CashflowCard `json:"income"`
	Spending    CashflowCard `json:"spending"`
	Surplus     CashflowCard `json:"surplus"`
	InvestedNet CashflowCard `json:"invested_net"`
	// Put in and taken out through the day cut; put in minus taken out equals invested_net.
	InvestedAppliedCents  int64 `json:"invested_applied_cents"`
	InvestedRedeemedCents int64 `json:"invested_redeemed_cents"`
	// Income by source through the same day cut as the income card; the rest of the card is other categories.
	SalaryCents      int64                       `json:"salary_cents"`
	RSUCents         int64                       `json:"rsu_cents"`
	OtherIncomeCents int64                       `json:"other_income_cents"`
	Categories       []CashflowThisMonthCategory `json:"categories"`
}

type CashflowMonth struct {
	Month                 string   `json:"month"`
	Current               bool     `json:"current"`
	Full                  bool     `json:"full"`
	AccountsCovered       int      `json:"accounts_covered"`
	AccountsInScope       int      `json:"accounts_in_scope"`
	IncomeCents           int64    `json:"income_cents"`
	SalaryCents           int64    `json:"salary_cents"`
	RSUCents              int64    `json:"rsu_cents"`
	OtherIncomeCents      int64    `json:"other_income_cents"`
	SpendingCents         int64    `json:"spending_cents"`
	SurplusCents          int64    `json:"surplus_cents"`
	InvestedNetCents      int64    `json:"invested_net_cents"`
	IntoLiquidityNetCents int64    `json:"into_liquidity_net_cents"`
	LeftInAccountsCents   int64    `json:"left_in_accounts_cents"`
	SavingsRate           *float64 `json:"savings_rate"`
	InvestmentIncomeCents int64    `json:"investment_income_cents"`
}

type CashflowIncomeLines struct {
	SalaryCents      int64 `json:"salary_cents"`
	RSUCents         int64 `json:"rsu_cents"`
	OtherIncomeCents int64 `json:"other_income_cents"`
	TotalCents       int64 `json:"total_cents"`
}

type CashflowMonthSplit struct {
	InvestedNetCents      int64 `json:"invested_net_cents"`
	IntoLiquidityNetCents int64 `json:"into_liquidity_net_cents"`
	LeftInAccountsCents   int64 `json:"left_in_accounts_cents"`
	SurplusCents          int64 `json:"surplus_cents"`
}

type CashflowMonthReview struct {
	SurplusCents          int64               `json:"surplus_cents"`
	InvestedNetCents      int64               `json:"invested_net_cents"`
	InvestedPctOfSurplus  *float64            `json:"invested_pct_of_surplus"`
	SavingsRate           *float64            `json:"savings_rate"`
	SavingsRate6m         *float64            `json:"savings_rate_6m"`
	Income                CashflowIncomeLines `json:"income"`
	InvestmentIncomeCents int64               `json:"investment_income_cents"`
	Split                 CashflowMonthSplit  `json:"split"`
}

type CashflowCategoryMonth struct {
	Month string        `json:"month"`
	Cents int64         `json:"cents"`
	Delta CashflowDelta `json:"delta"`
}

type CashflowCategoryTrend struct {
	Category       string                  `json:"category"`
	Months         []CashflowCategoryMonth `json:"months"`
	AverageCents   int64                   `json:"average_cents"`
	LastMonthDelta CashflowDelta           `json:"last_month_delta"`
}

type CashflowIncrease struct {
	Category      string `json:"category"`
	IncreaseCents int64  `json:"increase_cents"`
}

type CashflowCategories struct {
	Categories       []CashflowCategoryTrend `json:"categories"`
	BiggestIncreases []CashflowIncrease      `json:"biggest_increases"`
	MonthsUsed       int                     `json:"months_used"`
	Months           []string                `json:"months"`
}

type CashflowCommittedRow struct {
	ID                string `json:"id"`
	AccountID         string `json:"account_id"`
	Date              string `json:"date"`
	EffectiveDate     string `json:"effective_date"`
	Category          string `json:"category"`
	Sub               string `json:"sub"`
	Kind              string `json:"kind"`
	Cents             int64  `json:"cents"`
	InstallmentNumber *int   `json:"installment_number"`
	InstallmentTotal  *int   `json:"installment_total"`
}

type CashflowCommittedMonth struct {
	Month string                 `json:"month"`
	Cents int64                  `json:"cents"`
	Count int                    `json:"count"`
	Rows  []CashflowCommittedRow `json:"rows"`
}

type CashflowCommitted struct {
	DueNow     *CashflowCommittedMonth  `json:"due_now"`
	Months     []CashflowCommittedMonth `json:"months"`
	TotalCents int64                    `json:"total_cents"`
}

type CashflowOutputMonth struct {
	Month                      string `json:"month"`
	SurplusCents               int64  `json:"surplus_cents"`
	InvestedNetCents           int64  `json:"invested_net_cents"`
	InvestedAppliedCents       int64  `json:"invested_applied_cents"`
	InvestedRedeemedCents      int64  `json:"invested_redeemed_cents"`
	IntoLiquidityNetCents      int64  `json:"into_liquidity_net_cents"`
	IntoLiquidityAppliedCents  int64  `json:"into_liquidity_applied_cents"`
	IntoLiquidityRedeemedCents int64  `json:"into_liquidity_redeemed_cents"`
	LeftInAccountsCents        int64  `json:"left_in_accounts_cents"`
}

type CashflowOutputs struct {
	Months                      []CashflowOutputMonth `json:"months"`
	AverageMonthlySpendingCents *int64                `json:"average_monthly_spending_cents"`
	MonthsUsed                  int                   `json:"months_used"`
	LiquidityBalanceCents       *int64                `json:"liquidity_balance_cents"`
	ReserveSettingCents         *int64                `json:"reserve_setting_cents"`
	EmergencyReserveCents       *int64                `json:"emergency_reserve_cents"`
	ReserveCoverageMonths       *float64              `json:"reserve_coverage_months"`
	// True when liquidity moves cannot be told apart from real investments.
	InvestedUnreliable bool `json:"invested_unreliable"`
}

// CashflowLiquidity is the liquid balance from the configured tickers' position snapshots.
// Reserve fields are null when no reserve is configured.
type CashflowLiquidity struct {
	Configured            bool                     `json:"configured"`
	AsOfDate              *string                  `json:"as_of_date"`
	BalanceCents          *int64                   `json:"balance_cents"`
	ReserveSettingCents   *int64                   `json:"reserve_setting_cents"`
	EmergencyReserveCents *int64                   `json:"emergency_reserve_cents"`
	AvailableCents        *int64                   `json:"available_cents"`
	MissingCents          *int64                   `json:"missing_cents"`
	CoverageMonths        *float64                 `json:"coverage_months"`
	History               []CashflowLiquidityMonth `json:"history"`
}

type CashflowLiquidityMonth struct {
	Month        string `json:"month"`
	BalanceCents *int64 `json:"balance_cents"`
}

// CashflowWarningCode identifies a configuration gap in the cash flow summary.
type CashflowWarningCode string

const (
	CashflowWarningSalarySourceMissing      CashflowWarningCode = "salary_source_missing"
	CashflowWarningProviderSourceIncomplete CashflowWarningCode = "provider_source_incomplete"
	CashflowWarningMarketplaceSourceMissing CashflowWarningCode = "marketplace_source_missing"
	CashflowWarningConnectedSourceMissing   CashflowWarningCode = "connected_source_missing"
	CashflowWarningLiquidityMarkersMissing  CashflowWarningCode = "liquidity_markers_missing"
	CashflowWarningForeignAccountHeldOut    CashflowWarningCode = "foreign_account_held_out"
	CashflowWarningProviderNotListed        CashflowWarningCode = "provider_item_not_listed"
	CashflowWarningProviderNotReady         CashflowWarningCode = "provider_item_not_ready"
	CashflowWarningReserveMissing           CashflowWarningCode = "reserve_missing"
	CashflowWarningLiquidityTickerMissing   CashflowWarningCode = "liquidity_ticker_missing"
	CashflowWarningCreditsWithoutSource     CashflowWarningCode = "credits_without_source"
	CashflowWarningAccountNeverCompleted    CashflowWarningCode = "account_never_completed"
	CashflowWarningUnparsedDates            CashflowWarningCode = "unparsed_dates"
	CashflowWarningRuleSkipped              CashflowWarningCode = "rule_skipped"
	CashflowWarningProviderRSUStale         CashflowWarningCode = "provider_rsu_stale"
	CashflowWarningProviderRateMissing      CashflowWarningCode = "provider_rate_missing"
	CashflowWarningProviderConversionOpen   CashflowWarningCode = "provider_conversion_unmatched"
	CashflowWarningProviderDoubleCount      CashflowWarningCode = "provider_double_count"
)

// CashflowRuleCounts reports one description rule over all months. Match is its text, returned to the
// authenticated owner only. Skipped counts rows the rule would decide but for a category-only edit.
type CashflowRuleCounts struct {
	ID      string `json:"id"`
	Match   string `json:"match"`
	Applied int    `json:"applied"`
	Changed int    `json:"changed"`
	Skipped int    `json:"skipped"`
}

// CashflowRulesImport reports the startup import of CASHFLOW_RULES. Rule is the 1-based rule that failed
// validation, or 0 when no rule is named (a database error or a malformed value).
type CashflowRulesImport struct {
	Failed bool `json:"failed"`
	Rule   int  `json:"rule"`
}

// CashflowRulesList is GET /cashflow/rules. Rules are newest first; Imported is the startup import's marker.
type CashflowRulesList struct {
	Rules           []CashflowRuleView      `json:"rules"`
	OwnerCategories []CashflowOwnerCategory `json:"owner_categories"`
	Imported        bool                    `json:"imported"`
	RulesImport     CashflowRulesImport     `json:"rules_import"`
}

// CashflowRuleCreated is POST /cashflow/rules: the stored rule and its counts after the save.
type CashflowRuleCreated struct {
	Rule   CashflowRuleView   `json:"rule"`
	Counts CashflowRuleCounts `json:"counts"`
}

// CashflowRuleView is one stored rule. Count and LastMatchDate are over every month and come from the classifier;
// LastMatchDate is null when no row matches. InvalidReason is null unless the validator refused the rule.
type CashflowRuleView struct {
	ID            string  `json:"id"`
	Match         string  `json:"match"`
	AccountType   string  `json:"account_type"`
	Direction     string  `json:"direction"`
	Class         string  `json:"class"`
	Category      string  `json:"category"`
	MoveType      string  `json:"move_type"`
	Count         int     `json:"count"`
	LastMatchDate *string `json:"last_match_date"`
	Revision      int     `json:"revision"`
	Editable      bool    `json:"editable"`
	InvalidReason *string `json:"invalid_reason"`
	// Facts is null for an invalid rule. Its counts are over every month.
	Facts *CashflowRuleFacts `json:"facts"`
}

// CashflowRuleFacts says what a rule fits and why it decides none of some rows. Fits is the sum of the
// other five. NotNeeded is outside that sum: true when the rule decides a row and removing only it
// leaves every row it fits and decides with the same posted outcome.
type CashflowRuleFacts struct {
	Fits      int  `json:"fits"`
	Decided   int  `json:"decided"`
	Edited    int  `json:"edited"`
	Protected int  `json:"protected"`
	Future    int  `json:"future"`
	Newer     int  `json:"newer"`
	NotNeeded bool `json:"not_needed"`
}

// CashflowOwnerCategory is an owner category. InUse is true when an override of an existing transaction or any stored rule names it.
type CashflowOwnerCategory struct {
	Name  string `json:"name"`
	InUse bool   `json:"in_use"`
}

// CashflowObservability counts data the classifier could not place cleanly. All counts are
// zero when nothing is wrong; Accounts is never null.
type CashflowObservability struct {
	UncategorizedRows           int `json:"uncategorized_rows"`
	OrphanOverrides             int `json:"orphan_overrides"`
	OverrideCategoriesNotInSeed int `json:"override_categories_not_in_seed"`
	RecentCreditsWithoutSource  int `json:"recent_credits_without_source"`
	// Rows whose stored currency is empty, read as BRL. Omitted when zero.
	RowsWithoutCurrency int `json:"rows_without_currency,omitempty"`
	// Rows with no amount in reais: in no total and excluded from the conservation check. Omitted when zero.
	RowsWithoutReaisAmount int                            `json:"rows_without_reais_amount,omitempty"`
	Accounts               []CashflowObservabilityAccount `json:"accounts"`
}

// CashflowObservabilityAccount carries only generic labels and stored completion stamps:
// never the account id or name.
type CashflowObservabilityAccount struct {
	Type                   string `json:"type"`
	Subtype                string `json:"subtype"`
	HistoryCompleteAt      string `json:"history_complete_at"`
	HistoryFirstCompleteAt string `json:"history_first_complete_at"`
	HasTransactions        bool   `json:"has_transactions"`
}

// CashflowWarning is a notice. Message carries no configured values, except a rule's match text; Count is
// set only where a number of items is meaningful.
type CashflowWarning struct {
	Code    CashflowWarningCode `json:"code"`
	Message string              `json:"message"`
	Count   *int                `json:"count"`
}

type CashflowSummary struct {
	ThisMonth          CashflowThisMonth              `json:"this_month"`
	Months             []CashflowMonth                `json:"months"`
	MonthReview        map[string]CashflowMonthReview `json:"month_review"`
	Categories         CashflowCategories             `json:"categories"`
	Committed          CashflowCommitted              `json:"committed"`
	Outputs            CashflowOutputs                `json:"outputs"`
	Liquidity          CashflowLiquidity              `json:"liquidity"`
	Status             CashflowStatus                 `json:"status"`
	Bills              []CashflowBill                 `json:"bills"`
	Review             CashflowReview                 `json:"review"`
	Moves              CashflowMoves                  `json:"moves"`
	Warnings           []CashflowWarning              `json:"warnings"`
	InvestedUnreliable bool                           `json:"invested_unreliable"`
	Observability      CashflowObservability          `json:"observability"`
	OverrideCategories CashflowOverrideCategories     `json:"override_categories"`
	Rules              []CashflowRuleCounts           `json:"rules"`
	RulesImport        CashflowRulesImport            `json:"rules_import"`
}

// CashflowOverrideCategories lists the seeded category names an owner override can pick, by
// kind. Both lists are sorted by name and never nil; "Uncategorized" is never listed.
type CashflowOverrideCategories struct {
	Spending []string `json:"spending"`
	Income   []string `json:"income"`
}

// CashflowMoves holds, for each month in Months, the centavos that only moved.
// Cents is aligned with Months.
type CashflowMoves struct {
	Months []string           `json:"months"`
	Lines  []CashflowMoveLine `json:"lines"`
}

// CashflowMoveLineKey is the API key of one moves line.
type CashflowMoveLineKey string

const (
	CashflowMoveCardPayments     CashflowMoveLineKey = "card_payments"
	CashflowMoveOwnTransfers     CashflowMoveLineKey = "own_transfers"
	CashflowMoveIntoLiquidity    CashflowMoveLineKey = "into_liquidity"
	CashflowMoveOutOfLiquidity   CashflowMoveLineKey = "out_of_liquidity"
	CashflowMoveIntoInvestments  CashflowMoveLineKey = "into_investments"
	CashflowMoveOutOfInvestments CashflowMoveLineKey = "out_of_investments"
	CashflowMoveInvestmentTaxes  CashflowMoveLineKey = "investment_taxes"
	CashflowMoveAutoSweeps       CashflowMoveLineKey = "automatic_sweeps"
	CashflowMoveOtherManual      CashflowMoveLineKey = "other_manual"
)

type CashflowMoveLine struct {
	Line  CashflowMoveLineKey `json:"line"`
	Cents []int64             `json:"cents"`
}

// CashflowReview counts the rows waiting for the owner. ByReason has every known reason except
// no_reais_amount and exchange_rate_missing, which are present only while a row has them.
type CashflowReview struct {
	Total    int            `json:"total"`
	ByReason map[string]int `json:"by_reason"`
}

// CashflowStatus says how fresh the Open Finance data is and which items need attention.
type CashflowStatus struct {
	Syncing         bool                    `json:"syncing"`
	Stale           bool                    `json:"stale"`
	Failed          bool                    `json:"failed"`
	LastCompletedAt *string                 `json:"last_completed_at"`
	LastTerminal    *CashflowLastTerminal   `json:"last_terminal"`
	DataStopsAt     *string                 `json:"data_stops_at"`
	UnhealthyItems  []CashflowUnhealthyItem `json:"unhealthy_items"`
}

type CashflowLastTerminal struct {
	Status string `json:"status"`
	Detail string `json:"detail"`
	At     string `json:"at"`
}

type CashflowUnhealthyItem struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// CashflowBill compares a card bill's statement total with the sum of the rows tagged to it.
// Matches and DiffCents are null until the bill has closed and has a total.
type CashflowBill struct {
	BillID      string `json:"bill_id"`
	AccountID   string `json:"account_id"`
	Card        string `json:"card"`
	DueDate     string `json:"due_date"`
	ClosingDate string `json:"closing_date"`
	Status      string `json:"status"`
	TotalCents  *int64 `json:"total_cents"`
	Matches     *bool  `json:"matches"`
	DiffCents   *int64 `json:"diff_cents"`
}

// CashflowRulePreview is POST /cashflow/rules/preview: what a draft rule would change, computed without a write.
// Matches counts the rows of the account type whose text the draft reaches; Changed counts rows whose outcome
// or month moves; KeepManualEdit counts matching rows a kind or existing category keeps. TransactionDecided is
// set only when a transaction is named: false means the save would be refused.
type CashflowRulePreview struct {
	AccountType        string `json:"account_type"`
	Matches            int    `json:"matches"`
	Total              int    `json:"total"`
	Changed            int    `json:"changed"`
	ChangedMonths      int    `json:"changed_months"`
	KeepManualEdit     int    `json:"keep_manual_edit"`
	TransactionDecided *bool  `json:"transaction_decided"`
	// TransactionReason is why the named row cannot take the rule, in the form's words; null when it can.
	TransactionReason *string `json:"transaction_reason"`
	// SuggestedMatch is the text to offer for the named row when the draft has none.
	SuggestedMatch *string                    `json:"suggested_match,omitempty"`
	Months         []CashflowRulePreviewMonth `json:"months"`
	Rows           CashflowRulePreviewRows    `json:"rows"`
	// Overlap is set for a create or an edit; Delete is set for a delete.
	Overlap *CashflowRulePreviewOverlap `json:"overlap,omitempty"`
	Delete  *CashflowRulePreviewDelete  `json:"delete,omitempty"`
}

// CashflowRulePreviewOverlap counts, over the rows a saved rule decides: AlsoMatchedOlderRows are rows an older
// rule also matches, and AlsoMatchedOlderRules is the number of distinct older rules that do. NewerRules and
// NewerRows count the newer rules that decide some rows the saved rule reaches, and those rows.
type CashflowRulePreviewOverlap struct {
	AlsoMatchedOlderRows  int `json:"also_matched_older_rows"`
	AlsoMatchedOlderRules int `json:"also_matched_older_rules"`
	NewerRules            int `json:"newer_rules_win"`
	NewerRows             int `json:"newer_rules_win_rows"`
}

// CashflowRulePreviewDelete splits the rows a deleted rule decides: back to their classification without any
// rule, or to an older rule that also matches.
type CashflowRulePreviewDelete struct {
	ToOriginal  int `json:"to_original"`
	ToOlderRule int `json:"to_older_rule"`
}

// CashflowRulePreviewMonth is one month whose rows change, with its totals before and after the draft.
type CashflowRulePreviewMonth struct {
	Month                    string `json:"month"`
	SpendingBeforeCents      int64  `json:"spending_before_cents"`
	SpendingAfterCents       int64  `json:"spending_after_cents"`
	InvestedBeforeCents      int64  `json:"invested_before_cents"`
	InvestedAfterCents       int64  `json:"invested_after_cents"`
	IntoLiquidityBeforeCents int64  `json:"into_liquidity_before_cents"`
	IntoLiquidityAfterCents  int64  `json:"into_liquidity_after_cents"`
}

// CashflowRulePreviewRows is one page of the matching rows, newest first.
type CashflowRulePreviewRows struct {
	Page     int                      `json:"page"`
	PageSize int                      `json:"page_size"`
	Total    int                      `json:"total"`
	Items    []CashflowRulePreviewRow `json:"items"`
}

// CashflowRulePreviewRow is one matching row with its outcome before and after the draft.
type CashflowRulePreviewRow struct {
	ID          string                     `json:"id"`
	Date        string                     `json:"date"`
	Description string                     `json:"description"`
	ManualEdit  bool                       `json:"manual_edit"`
	Changed     bool                       `json:"changed"`
	Before      CashflowRulePreviewOutcome `json:"before"`
	After       CashflowRulePreviewOutcome `json:"after"`
}

// CashflowRulePreviewOutcome is where a row lands: its bucket, sub (for a move or investment, the type), category
// and effective month. Sub is what tells apart two outcomes in the same bucket, such as two kinds of move.
type CashflowRulePreviewOutcome struct {
	Bucket   string `json:"bucket"`
	Sub      string `json:"sub"`
	Category string `json:"category"`
	Month    string `json:"month"`
}
