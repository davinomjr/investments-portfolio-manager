// Mirrors the JSON of GET /cashflow/summary. Money is integer centavos (`_cents`).
// Fields typed `| null` are nullable in the API response.

export const DELTA_FLAG = {
  NONE: "none",
  GOOD: "good",
  BAD: "bad",
} as const;
export type DeltaFlag = (typeof DELTA_FLAG)[keyof typeof DELTA_FLAG];

export const BILL_STATUS = {
  OPEN: "open",
  CLOSED: "closed",
} as const;
export type BillStatus = (typeof BILL_STATUS)[keyof typeof BILL_STATUS];

export const TERMINAL_STATUS = {
  COMPLETED: "completed",
  FAILED: "failed",
} as const;
export type TerminalStatus = (typeof TERMINAL_STATUS)[keyof typeof TERMINAL_STATUS];

export const WARNING_CODE = {
  SALARY_SOURCE_MISSING: "salary_source_missing",
  PROVIDER_SOURCE_INCOMPLETE: "provider_source_incomplete",
  MARKETPLACE_SOURCE_MISSING: "marketplace_source_missing",
  CONNECTED_SOURCE_MISSING: "connected_source_missing",
  LIQUIDITY_MARKERS_MISSING: "liquidity_markers_missing",
  RESERVE_MISSING: "reserve_missing",
  LIQUIDITY_TICKER_MISSING: "liquidity_ticker_missing",
  CREDITS_WITHOUT_SOURCE: "credits_without_source",
  ACCOUNT_NEVER_COMPLETED: "account_never_completed",
  UNPARSED_DATES: "unparsed_dates",
  RULE_SKIPPED: "rule_skipped",
  FOREIGN_ACCOUNT_HELD_OUT: "foreign_account_held_out",
  PROVIDER_NOT_LISTED: "provider_item_not_listed",
  PROVIDER_NOT_READY: "provider_item_not_ready",
  PROVIDER_RSU_STALE: "provider_rsu_stale",
  PROVIDER_RATE_MISSING: "provider_rate_missing",
  PROVIDER_CONVERSION_UNMATCHED: "provider_conversion_unmatched",
  PROVIDER_DOUBLE_COUNT: "provider_double_count",
} as const;
export type WarningCode = (typeof WARNING_CODE)[keyof typeof WARNING_CODE];

export const REVIEW_REASON = {
  BANK_TRANSFERS: "bank_transfers",
  UNCATEGORIZED: "uncategorized",
  EXCHANGE: "exchange",
  OWN_ACCOUNT_ELSEWHERE: "own_account_elsewhere",
  // A row with no amount in reais: in no total, its amount is null.
  NO_REAIS_AMOUNT: "no_reais_amount",
  // A dollar row waiting for its rate: in no total until a rate exists.
  EXCHANGE_RATE_MISSING: "exchange_rate_missing",
  // A dollar row of the provider account that no step counts yet.
  FOREIGN_ACCOUNT: "foreign_account_transaction",
} as const;
export type ReviewReason = (typeof REVIEW_REASON)[keyof typeof REVIEW_REASON];

export const MOVE_LINE = {
  CARD_PAYMENTS: "card_payments",
  OWN_TRANSFERS: "own_transfers",
  INTO_LIQUIDITY: "into_liquidity",
  OUT_OF_LIQUIDITY: "out_of_liquidity",
  INTO_INVESTMENTS: "into_investments",
  OUT_OF_INVESTMENTS: "out_of_investments",
  INVESTMENT_TAXES: "investment_taxes",
  AUTOMATIC_SWEEPS: "automatic_sweeps",
  OTHER_MANUAL: "other_manual",
} as const;
export type MoveLine = (typeof MOVE_LINE)[keyof typeof MOVE_LINE];

export type Delta = {
  flag: DeltaFlag;
  is_new: boolean;
  pct: number | null;
};

export type Card = {
  current_cents: number;
  usual_cents: number | null;
  delta: Delta;
};

export type CashflowStatus = {
  syncing: boolean;
  stale: boolean;
  failed: boolean;
  last_completed_at: string | null;
  last_terminal: { status: TerminalStatus; detail: string; at: string } | null;
  data_stops_at: string | null;
  unhealthy_items: { name: string; reason: string }[];
};

export type CashflowWarning = {
  code: WarningCode;
  message: string;
  count: number | null;
};

export type ThisMonth = {
  day: number;
  month: string;
  months_used: number;
  income: Card;
  spending: Card;
  surplus: Card;
  invested_net: Card;
  // Optional so a frontend deployed before the backend still renders; the card leaves its line out when absent.
  invested_applied_cents?: number;
  invested_redeemed_cents?: number;
  // Income by source through the same day cut as the income card; absent from an older API.
  salary_cents?: number;
  rsu_cents?: number;
  other_income_cents?: number;
  categories: {
    category: string;
    current_cents: number;
    usual_cents: number | null;
    delta: Delta;
  }[];
};

export type MonthSummary = {
  month: string;
  current: boolean;
  full: boolean;
  accounts_covered: number;
  accounts_in_scope: number;
  income_cents: number;
  salary_cents: number;
  rsu_cents: number;
  other_income_cents: number;
  spending_cents: number;
  surplus_cents: number;
  invested_net_cents: number;
  into_liquidity_net_cents: number;
  left_in_accounts_cents: number;
  investment_income_cents: number;
  // A ratio from 0 to 1.
  savings_rate: number | null;
};

export type MonthReview = {
  surplus_cents: number;
  invested_net_cents: number;
  // A percentage from 0 to 100, not a ratio.
  invested_pct_of_surplus: number | null;
  // Ratios from 0 to 1.
  savings_rate: number | null;
  savings_rate_6m: number | null;
  investment_income_cents: number;
  income: {
    salary_cents: number;
    rsu_cents: number;
    other_income_cents: number;
    total_cents: number;
  };
  split: {
    invested_net_cents: number;
    into_liquidity_net_cents: number;
    left_in_accounts_cents: number;
    surplus_cents: number;
  };
};

export type CategoryMonthCell = {
  month: string;
  cents: number;
  delta: Delta;
};

export type CategoryRow = {
  category: string;
  months: CategoryMonthCell[];
  average_cents: number;
  last_month_delta: Delta;
};

export type CategoriesReport = {
  months_used: number;
  months: string[];
  categories: CategoryRow[];
  biggest_increases: { category: string; increase_cents: number }[];
};

export type CommittedRow = {
  id: string;
  account_id: string;
  date: string;
  effective_date: string;
  category: string;
  sub: string;
  kind: string;
  cents: number;
  installment_number: number | null;
  installment_total: number | null;
};

export type CommittedMonth = {
  month: string;
  cents: number;
  count: number;
  rows: CommittedRow[];
};

export type Committed = {
  total_cents: number;
  due_now: CommittedMonth | null;
  months: CommittedMonth[];
};

export type Liquidity = {
  configured: boolean;
  as_of_date: string | null;
  balance_cents: number | null;
  reserve_setting_cents: number | null;
  emergency_reserve_cents: number | null;
  available_cents: number | null;
  missing_cents: number | null;
  coverage_months: number | null;
  history: { month: string; balance_cents: number | null }[];
};

export type Bill = {
  bill_id: string;
  account_id: string;
  card: string;
  due_date: string;
  closing_date: string;
  status: BillStatus;
  total_cents: number | null;
  matches: boolean | null;
  diff_cents: number | null;
};

export type Review = {
  total: number;
  // A reason with no rows is absent from the response; absent reads as zero.
  by_reason: Partial<Record<ReviewReason, number>>;
};

export type Moves = {
  months: string[];
  lines: { line: MoveLine; cents: number[] }[];
};

// The kinds an owner override can set. Natural (no override) is not a kind on the wire.
export const OVERRIDE_KIND = {
  SPENDING: "spending",
  INCOME: "income",
  MOVE: "move",
  INVESTMENT_INCOME: "investment_income",
} as const;
export type OverrideKind = (typeof OVERRIDE_KIND)[keyof typeof OVERRIDE_KIND];

// A row's kind without the owner's override: "" when the row is not counted yet.
export type NaturalKind = OverrideKind | "";

// The move types an owner can give a move. Untyped is allowed only on a card purchase.
export const MOVE_TYPE = {
  CARD_PAYMENT: "card_payment",
  OWN_TRANSFER: "own_transfer",
  INVESTMENT: "investment",
} as const;
export type MoveType = (typeof MOVE_TYPE)[keyof typeof MOVE_TYPE];

export const BUCKET = {
  SPENDING: "spending",
  INCOME: "income",
  MOVE: "move",
  INVESTMENT_INCOME: "investment_income",
  NOT_COUNTED_YET: "not_counted_yet",
  COMMITTED: "committed",
} as const;
export type CashflowBucket = (typeof BUCKET)[keyof typeof BUCKET];

export const TRANSACTION_SUB = {
  OWN_TRANSFER: "own_transfer",
  OTHER_MANUAL: "other_manual",
  CARD_PAYMENT: "card_payment",
  INVESTMENT_TAX: "investment_tax",
  AUTOMATIC_SWEEP: "automatic_sweep",
  LIQUIDITY_IN: "liquidity_in",
  LIQUIDITY_OUT: "liquidity_out",
  INVESTMENT_IN: "investment_in",
  INVESTMENT_OUT: "investment_out",
  NONE: "",
} as const;
export type TransactionSub = (typeof TRANSACTION_SUB)[keyof typeof TRANSACTION_SUB];

export const TRANSACTION_STATUS = {
  PENDING: "PENDING",
  POSTED: "POSTED",
} as const;
export type TransactionStatus = (typeof TRANSACTION_STATUS)[keyof typeof TRANSACTION_STATUS];

export const ACCOUNT_TYPE = {
  BANK: "BANK",
  CREDIT: "CREDIT",
} as const;
export type AccountType = (typeof ACCOUNT_TYPE)[keyof typeof ACCOUNT_TYPE];

export type OverrideCategories = {
  spending: string[];
  income: string[];
};

// A nil field is unset. Category is the owner's chosen name, "" when only the kind is set.
export type CashflowTransactionOverride = {
  category: string;
  month_offset: number | null;
  kind: OverrideKind | null;
  reviewed: boolean | null;
  // Stored only under kind move; null or absent when the move is untyped.
  move_type?: MoveType | null;
};

// review_reason is "" for a row outside the queue.
export type TransactionReviewReason = ReviewReason | "";

export type CashflowTransaction = {
  id: string;
  account_id: string;
  account: string;
  account_type: AccountType;
  date: string;
  description: string;
  // Null when the row has no amount in reais: it is in no total and shows no figure.
  cents: number | null;
  bucket: CashflowBucket;
  natural_kind: NaturalKind;
  sub: TransactionSub;
  category: string;
  review_reason: TransactionReviewReason;
  effective_month: string;
  effective_date: string;
  status: TransactionStatus;
  override: CashflowTransactionOverride | null;
  rule_id: string | null;
  // The deciding rule's match text, shown in place of its id.
  rule_match: string | null;
  // The move types this row can take, from the server; empty when it takes none.
  move_types: MoveType[];
  // A card debit: the one move row that may stay untyped ("Other moves (manual)").
  card_purchase: boolean;
  // Converted rows of the foreign account only; absent from an older backend and for other rows.
  // dollar_cents is signed like cents; rate is the stored decimal text, absent when no rate exists.
  dollar_cents?: number | null;
  rate?: string | null;
  rate_provisional?: boolean | null;
};

export type CashflowTransactionsPage = {
  items: CashflowTransaction[];
  total: number;
  page: number;
  page_size: number;
};

export type CashflowReviewItem = CashflowTransaction & {
  reason: ReviewReason;
};

export type CashflowReviewPage = {
  items: CashflowReviewItem[];
  total: number;
  page: number;
  page_size: number;
};

export type Observability = {
  uncategorized_rows: number;
  orphan_overrides: number;
  override_categories_not_in_seed: number;
  recent_credits_without_source: number;
  accounts: {
    type: string;
    subtype: string;
    history_complete_at: string;
    history_first_complete_at: string;
    has_transactions: boolean;
  }[];
};

export type OutputsMonth = {
  month: string;
  surplus_cents: number;
  invested_net_cents: number;
  invested_applied_cents: number;
  invested_redeemed_cents: number;
  into_liquidity_net_cents: number;
  into_liquidity_applied_cents: number;
  into_liquidity_redeemed_cents: number;
  left_in_accounts_cents: number;
};

export type Outputs = {
  months: OutputsMonth[];
  average_monthly_spending_cents: number | null;
  liquidity_balance_cents: number | null;
  reserve_setting_cents: number | null;
  emergency_reserve_cents: number | null;
  reserve_coverage_months: number | null;
  months_used: number;
  invested_unreliable: boolean;
};

// The startup import of CASHFLOW_RULES. Rule is the 1-based rule that failed validation, or 0 when none is named.
export type CashflowRulesImport = {
  failed: boolean;
  rule: number;
};

export type CashflowSummary = {
  status: CashflowStatus;
  warnings: CashflowWarning[];
  invested_unreliable: boolean;
  rules_import?: CashflowRulesImport;
  this_month: ThisMonth;
  months: MonthSummary[];
  month_review: Record<string, MonthReview>;
  categories: CategoriesReport;
  committed: Committed;
  liquidity: Liquidity;
  bills: Bill[];
  review: Review;
  moves: Moves;
  observability: Observability;
  override_categories: OverrideCategories;
  outputs: Outputs;
};

// What a rule fits and why it decides none of some rows, over every month. Absent from an old backend.
export type CashflowRuleFacts = {
  fits: number;
  decided: number;
  edited: number;
  protected: number;
  future: number;
  newer: number;
  not_needed: boolean;
};

// A stored description rule as GET /cashflow/rules lists it. Editable is false for a shape the form cannot express.
export type CashflowRuleView = {
  id: string;
  match: string;
  account_type: string;
  direction: string;
  class: string;
  category: string;
  move_type: string;
  count: number;
  last_match_date: string | null;
  revision: number;
  editable: boolean;
  invalid_reason: string | null;
  // Null for an invalid rule; undefined when the backend predates the field.
  facts?: CashflowRuleFacts | null;
};

export type CashflowRulesList = {
  rules: CashflowRuleView[];
  owner_categories: { name: string; in_use: boolean }[];
  imported: boolean;
  rules_import: CashflowRulesImport;
};

export type CashflowRulePreviewMonth = {
  month: string;
  spending_before_cents: number;
  spending_after_cents: number;
  invested_before_cents: number;
  invested_after_cents: number;
  into_liquidity_before_cents: number;
  into_liquidity_after_cents: number;
};

export type CashflowRulePreviewOverlap = {
  also_matched_older_rows: number;
  also_matched_older_rules: number;
  newer_rules_win: number;
  newer_rules_win_rows: number;
};

export type CashflowRulePreviewOutcome = {
  bucket: CashflowBucket;
  // The move or investment type, empty when the bucket has none.
  sub: string;
  category: string;
  month: string;
};

export type CashflowRulePreviewRow = {
  id: string;
  date: string;
  description: string;
  manual_edit: boolean;
  changed: boolean;
  before: CashflowRulePreviewOutcome;
  after: CashflowRulePreviewOutcome;
};

// One page of the rows the draft text matches, newest first.
export type CashflowRulePreviewRows = {
  page: number;
  page_size: number;
  total: number;
  items: CashflowRulePreviewRow[];
};

// POST /cashflow/rules/preview for a create or an edit. Overlap is set for both; Delete is not used here.
export type CashflowRulePreview = {
  account_type: string;
  matches: number;
  total: number;
  changed: number;
  changed_months: number;
  keep_manual_edit: number;
  // Set only when the request names a transaction: false means the save would be refused.
  transaction_decided?: boolean | null;
  // Why the named row cannot take the draft, in fixed words; null or absent when it can.
  transaction_reason?: string | null;
  // The text to offer for the named row when the draft has none.
  suggested_match?: string;
  months: CashflowRulePreviewMonth[];
  rows: CashflowRulePreviewRows;
  overlap?: CashflowRulePreviewOverlap;
  // Set for a delete preview only.
  delete?: RuleDeleteSummary | null;
};

// The rows a delete sends back: to their original classification, or to an older rule that also matches.
// Manual edits are not counted; they stay.
export type RuleDeleteSummary = {
  to_original: number;
  to_older_rule: number;
};

// One rule's counts over every month, as the save response reports them after the write.
export type CashflowRuleCounts = {
  id: string;
  match: string;
  applied: number;
  changed: number;
  skipped: number;
};

// PUT and POST /cashflow/rules: the stored rule and its counts after the save.
export type CashflowRuleSaved = {
  rule: CashflowRuleView;
  counts: CashflowRuleCounts;
};
