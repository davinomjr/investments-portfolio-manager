import type { CashflowSummary } from "./cashflow-types";

export type { CashflowSummary } from "./cashflow-types";

export type Position = {
  ticker: string;
  company_name?: string;
  asset_type: string;
  quantity: number;
  avg_price: number;
  avg_price_manual: boolean;
  currency: string;
  broker: string | null;
  source: string;
  last_updated: string;
  hidden: boolean;
  market_value_brl: number;
  cost_basis_brl: number;
  last_price: number | null;
  day_change_pct: number | null;
  pnl_brl: number;
  pnl_pct: number | null;
  quote_status: "live" | "stale" | "missing";
  quote_fetched_at?: string;
};

export type Allocation = {
  ticker: string;
  company_name?: string;
  asset_type: string;
  source?: string;
  market_value: number;
  weight: number;
};

export type Portfolio = {
  total_positions: number;
  estimated_cost_basis: number;
  market_value_brl: number;
  pnl_brl: number;
  pnl_pct: number | null;
  quotes_status: "live" | "partial" | "unavailable";
  allocations: Allocation[];
};

export type PortfolioHistoryPoint = {
  date: string;
  market_value_brl: number;
  cost_basis_brl: number;
  by_asset_type: Record<string, number>;
};

export type PortfolioHistory = {
  points: PortfolioHistoryPoint[];
};

export type QuarterlyResultItem = {
  ticker: string;
  company_name: string | null;
  asset_type: string;
  report_date: string | null;
  revenue: number | null;
  net_income: number | null;
  net_margin: number | null;
  dividend_yield_12m: number | null;
  sentiment: TickerSentiment | null;
  highlights: string[];
  status: string;
  message: string | null;
};

export type SentimentSource = {
  source_type: string;
  provider: string;
  title: string;
  url: string;
  published_at: string | null;
  excerpt: string | null;
  score: number | null;
  weight: number;
};

export type TickerSentiment = {
  status: string;
  label: string | null;
  score: number | null;
  confidence: number | null;
  trend: string | null;
  source_count: number;
  last_refreshed_at: string | null;
  is_stale: boolean;
  message: string | null;
  sources: SentimentSource[];
};

export type QuarterlyResultsResponse = {
  provider: string;
  configured: boolean;
  message: string | null;
  items: QuarterlyResultItem[];
};

export type FIIResultItem = {
  ticker: string;
  company_name: string | null;
  asset_type: string;
  price: number | null;
  dividend_yield: number | null;
  pvp: number | null;
  ffo_yield: number | null;
  dividend_per_unit: number | null;
  cap_rate: number | null;
  vacancy_rate: number | null;
  avg_daily_volume: number | null;
  status: string;
  message: string | null;
};

export type FIIResultsResponse = { items: FIIResultItem[] };

export type MonteCarloParams = {
  years: number;
  simulations: number;
  expected_return: number;
  volatility: number;
};

export type MonteCarloYearPoint = {
  year: number;
  p10: number;
  p50: number;
  p90: number;
  average: number;
  best_case: number;
  worst_case: number;
  prob_positive: number;
};

export type MonteCarloResponse = {
  initial_value: number;
  params: MonteCarloParams;
  timeline: MonteCarloYearPoint[];
  message: string;
};

export type ImportJobResponse = {
  id: number;
  source: string;
  status: string;
  detail?: string;
  created_at: string;
  updated_at: string;
};

const API_BASE = process.env.INTERNAL_API_BASE_URL ?? "http://127.0.0.1:8000";

async function serverFetch(path: string): Promise<Response> {
  const { cookies } = await import("next/headers");
  const jar = await cookies();
  const token = jar.get("auth_token")?.value;
  return fetch(`${API_BASE}${path}`, {
    cache: "no-store",
    headers: token ? { Cookie: `auth_token=${token}` } : {},
  });
}

export async function fetchPortfolio(): Promise<Portfolio> {
  const response = await serverFetch("/portfolio");
  if (!response.ok) {
    throw new Error("Failed to load portfolio.");
  }
  return response.json();
}

// History is supplementary: a failure (e.g. backend not yet deployed with the
// endpoint) renders an empty chart instead of failing the whole dashboard.
export async function fetchPortfolioHistory(): Promise<PortfolioHistory> {
  const response = await serverFetch("/portfolio/history");
  if (!response.ok) {
    return { points: [] };
  }
  return response.json();
}

export async function fetchPositions(): Promise<Position[]> {
  const response = await serverFetch("/positions");
  if (!response.ok) {
    throw new Error("Failed to load positions.");
  }
  return response.json();
}

export async function fetchQuarterlyResults(): Promise<QuarterlyResultsResponse> {
  const response = await serverFetch("/stocks/latest-results");
  if (!response.ok) {
    throw new Error("Failed to load latest quarter results.");
  }
  return response.json();
}

export async function fetchFIIResults(): Promise<FIIResultsResponse> {
  const response = await serverFetch("/fiis/latest-results");
  if (!response.ok) {
    throw new Error("Failed to load FII results.");
  }
  return response.json();
}

export async function fetchLatestImportJob(sources?: string[]): Promise<ImportJobResponse | null> {
  const path = sources && sources.length > 0
    ? `/portfolio/import-jobs/latest?source=${encodeURIComponent(sources.join(","))}`
    : "/portfolio/import-jobs/latest";
  const response = await serverFetch(path);
  if (response.status === 404) return null;
  if (!response.ok) throw new Error("Failed to load latest import job.");
  return response.json();
}

export async function setPositionsVisibility(visible: boolean): Promise<void> {
  const base = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
  const response = await fetch(`${base}/api/positions/visibility`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ visible }),
  });
  if (!response.ok && response.status !== 204) {
    throw new Error("Failed to update positions visibility.");
  }
}

// Stores a user-entered average price (kept across syncs); null clears it.
export async function setManualAvgPrice(ticker: string, avgPrice: number | null): Promise<void> {
  const base = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
  const response = await fetch(`${base}/api/positions/${encodeURIComponent(ticker)}/avg-price`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ avg_price: avgPrice }),
  });
  if (!response.ok && response.status !== 204) {
    const payload = await response.json().catch(() => ({}));
    throw new Error(payload.detail ?? "Failed to update average price.");
  }
}

export type RemovedPosition = {
  ticker: string;
  company_name?: string;
  asset_type: string;
  currency: string;
  quantity: number;
  avg_price: number;
  market_value_brl: number;
  last_seen: string;
};

// Recently held positions that a sync removed. Supplementary: a failure
// renders nothing rather than failing the dashboard.
export async function fetchRemovedPositions(): Promise<RemovedPosition[]> {
  const response = await serverFetch("/positions/removed");
  if (!response.ok) return [];
  return response.json();
}

// Re-creates a removed position from its most recent daily snapshot.
export async function restorePosition(ticker: string): Promise<void> {
  const base = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
  const response = await fetch(`${base}/api/positions/${encodeURIComponent(ticker)}/restore`, { method: "POST" });
  if (!response.ok && response.status !== 204) {
    const payload = await response.json().catch(() => ({}));
    throw new Error(payload.detail ?? "Failed to restore position.");
  }
}

// Hides a removed position the user doesn't want to restore.
export async function dismissRemovedPosition(ticker: string): Promise<void> {
  const base = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
  const response = await fetch(`${base}/api/positions/${encodeURIComponent(ticker)}/dismiss-removed`, { method: "POST" });
  if (!response.ok && response.status !== 204) {
    const payload = await response.json().catch(() => ({}));
    throw new Error(payload.detail ?? "Failed to dismiss position.");
  }
}

// Deletes a held position, e.g. one the sync source no longer reports.
export async function removePosition(ticker: string): Promise<void> {
  const base = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
  const response = await fetch(`${base}/api/positions/${encodeURIComponent(ticker)}`, { method: "DELETE" });
  if (!response.ok && response.status !== 204) {
    const payload = await response.json().catch(() => ({}));
    throw new Error(payload.detail ?? "Failed to remove position.");
  }
}

// Messages are fixed per status so a backend error body never reaches the page.
export const CASHFLOW_UNAVAILABLE_MESSAGE = "Cash flow is unavailable right now.";
export const CASHFLOW_NOT_SIGNED_IN_MESSAGE = "Not signed in.";
export const CASHFLOW_LOAD_FAILED_MESSAGE = "Could not load cash flow.";
const STATUS_INTERNAL_ERROR = 500;
const STATUS_UNAUTHORIZED = 401;

export function cashflowErrorMessage(status: number): string {
  if (status === STATUS_INTERNAL_ERROR) return CASHFLOW_UNAVAILABLE_MESSAGE;
  if (status === STATUS_UNAUTHORIZED) return CASHFLOW_NOT_SIGNED_IN_MESSAGE;
  return CASHFLOW_LOAD_FAILED_MESSAGE;
}

export class CashflowFetchError extends Error {
  readonly status: number;

  constructor(status: number, message: string = cashflowErrorMessage(status)) {
    super(message);
    this.name = "CashflowFetchError";
    this.status = status;
  }
}

export async function fetchCashflowSummary(): Promise<CashflowSummary> {
  const response = await serverFetch("/cashflow/summary");
  if (!response.ok) {
    throw new CashflowFetchError(response.status);
  }
  // A non-JSON body makes response.json() throw a SyntaxError whose message can quote the body.
  try {
    return await response.json();
  } catch {
    throw new CashflowFetchError(response.status, CASHFLOW_LOAD_FAILED_MESSAGE);
  }
}

export async function fetchMonteCarloSimulation(
  query: Partial<{ years: number; simulations: number; expected_return: number; volatility: number }> = {},
): Promise<MonteCarloResponse> {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined) {
      params.set(key, String(value));
    }
  }
  const path = params.size > 0 ? `/portfolio/monte-carlo?${params.toString()}` : "/portfolio/monte-carlo";
  const response = await serverFetch(path);
  if (!response.ok) {
    throw new Error("Failed to load Monte Carlo simulation.");
  }
  return response.json();
}
