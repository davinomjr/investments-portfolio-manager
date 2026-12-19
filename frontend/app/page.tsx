export const dynamic = "force-dynamic";

import { AllocationChart } from "@/components/allocation-chart";
import { HistoryChart } from "@/components/history-chart";
import { PositionsTable } from "@/components/positions-table";
import { RemovedPositions } from "@/components/removed-positions";
import { SummaryCards } from "@/components/summary-cards";
import { SyncPanel } from "@/components/sync-panel";
import {
  fetchLatestImportJob,
  fetchPortfolio,
  fetchPortfolioHistory,
  fetchPositions,
  fetchRemovedPositions,
  type ImportJobResponse,
  type Portfolio,
  type PortfolioHistory,
  type Position,
  type RemovedPosition,
} from "@/lib/api";

const EMPTY_PORTFOLIO: Portfolio = {
  total_positions: 0,
  estimated_cost_basis: 0,
  market_value_brl: 0,
  pnl_brl: 0,
  pnl_pct: null,
  quotes_status: "unavailable",
  allocations: [],
};

export default async function HomePage() {
  let portfolio: Portfolio = EMPTY_PORTFOLIO;
  let positions: Position[] = [];
  let history: PortfolioHistory = { points: [] };
  let latestIbkrJob: ImportJobResponse | null = null;
  let latestPluggyJob: ImportJobResponse | null = null;
  let latestAccountsJob: ImportJobResponse | null = null;
  let removedPositions: RemovedPosition[] = [];
  let loadError: string | null = null;

  try {
    [portfolio, positions, history, latestIbkrJob, latestPluggyJob, latestAccountsJob, removedPositions] = await Promise.all([
      fetchPortfolio(),
      fetchPositions(),
      fetchPortfolioHistory(),
      fetchLatestImportJob(["ibkr"]),
      fetchLatestImportJob(["pluggy"]),
      fetchLatestImportJob(["pluggy_accounts"]),
      fetchRemovedPositions(),
    ]);
  } catch (error) {
    loadError = error instanceof Error ? error.message : "Failed to load portfolio data.";
  }

  return (
    <main className="mx-auto flex min-h-screen max-w-7xl flex-col gap-6 px-4 py-8 md:gap-8 md:px-10 md:py-10">
      <section className="flex items-baseline justify-between gap-4">
        <h1 className="text-xl font-semibold leading-tight sm:text-2xl">Portfolio</h1>
        <p className="text-xs text-white/55 sm:text-sm">Open Finance and IBKR holdings</p>
      </section>

      <SyncPanel latestIbkrJob={latestIbkrJob} latestPluggyJob={latestPluggyJob} latestAccountsJob={latestAccountsJob} />
      {loadError ? (
        <section className="rounded-[2rem] border border-white/15 bg-white/10 p-5 text-sm text-white">
          {loadError} Start the Go backend and refresh this page.
        </section>
      ) : null}
      <RemovedPositions positions={removedPositions} />
      <SummaryCards portfolio={portfolio} />
      <HistoryChart points={history.points} />

      <section className="grid gap-8 lg:grid-cols-3 lg:items-start">
        <AllocationChart allocations={portfolio.allocations} />
        <div className="lg:col-span-2">
          <PositionsTable positions={positions} />
        </div>
      </section>
    </main>
  );
}
