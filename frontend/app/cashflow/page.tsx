export const dynamic = "force-dynamic";

import { redirect } from "next/navigation";
import { CASHFLOW_LOAD_FAILED_MESSAGE, CashflowFetchError, fetchCashflowSummary } from "@/lib/api";
import type { CashflowSummary } from "@/lib/cashflow-types";
import { CashflowBanner } from "@/components/cashflow-banner";
import { CashflowHeader } from "@/components/cashflow-header";
import { CashflowWarnings } from "@/components/cashflow-warnings";
import { CashflowSection } from "@/components/cashflow-section";
import { CashflowThisMonth } from "@/components/cashflow-this-month";
import { CashflowMonthReview } from "@/components/cashflow-month-review";
import { pickerMonths } from "@/lib/cashflow-month-review";
import { CashflowLiquidity } from "@/components/cashflow-liquidity";
import { CashflowTwelveMonths } from "@/components/cashflow-twelve-months";
import { CashflowCategories } from "@/components/cashflow-categories";
import { CashflowCommitted } from "@/components/cashflow-committed";
import { CashflowBills } from "@/components/cashflow-bills";
import { CashflowMoves } from "@/components/cashflow-moves";
import { CashflowReview } from "@/components/cashflow-review";
import { CashflowOverrideProvider } from "@/components/cashflow-override-context";
import { REVIEW_SECTION_NUMBER, REVIEW_SECTION_TITLE } from "@/lib/cashflow-review";

const STATUS_UNAUTHORIZED = 401;

export default async function CashflowPage() {
  let loadError: string | null = null;
  let summary: CashflowSummary | null = null;

  try {
    summary = await fetchCashflowSummary();
  } catch (error) {
    if (error instanceof CashflowFetchError && error.status === STATUS_UNAUTHORIZED) {
      redirect("/login");
    }
    loadError = error instanceof CashflowFetchError ? error.message : CASHFLOW_LOAD_FAILED_MESSAGE;
  }

  if (loadError !== null || summary === null) {
    return (
      <main className="mx-auto flex min-h-screen max-w-7xl flex-col gap-6 px-4 py-8 md:gap-8 md:px-10 md:py-10">
        <section className="rounded-[2rem] border border-white/15 bg-white/10 p-5 text-sm text-white">
          {loadError} Reload this page to try again.
        </section>
      </main>
    );
  }

  return (
    <CashflowOverrideProvider categories={summary.override_categories}>
    <main className="mx-auto flex min-h-screen max-w-7xl flex-col gap-6 px-4 py-8 md:gap-8 md:px-10 md:py-10">
      <CashflowHeader status={summary.status} now={new Date()} review={summary.review} />
      <CashflowBanner status={summary.status} />
      <CashflowWarnings warnings={summary.warnings} investedUnreliable={summary.invested_unreliable} />
      <CashflowSection number={1} title="This Month So Far">
        <CashflowThisMonth thisMonth={summary.this_month} categoriesReport={summary.categories} />
      </CashflowSection>
      <CashflowSection number={2} title="Month Review">
        <CashflowMonthReview
          monthKeys={pickerMonths(summary.month_review, summary.months)}
          monthReview={summary.month_review}
          outputs={{ average_monthly_spending_cents: summary.outputs.average_monthly_spending_cents, months_used: summary.outputs.months_used }}
          liquidity={{ coverage_months: summary.liquidity.coverage_months, reserve_setting_cents: summary.liquidity.reserve_setting_cents }}
        />
      </CashflowSection>
      <CashflowSection number={3} title="Liquidity">
        <CashflowLiquidity liquidity={summary.liquidity} />
      </CashflowSection>
      <CashflowTwelveMonths months={summary.months} />
      <CashflowSection number={5} title="Categories">
        <CashflowCategories categories={summary.categories} />
      </CashflowSection>
      <CashflowSection number={REVIEW_SECTION_NUMBER} title={REVIEW_SECTION_TITLE}>
        <CashflowReview review={summary.review} />
      </CashflowSection>
      <CashflowSection number={7} title="Committed">
        <CashflowCommitted committed={summary.committed} currentMonth={summary.this_month.month} />
      </CashflowSection>
      <CashflowSection number={8} title="Card Bills">
        <CashflowBills bills={summary.bills} currentYear={Number(summary.this_month.month.slice(0, 4))} />
      </CashflowSection>
      <CashflowSection number={9} title="Moves">
        <CashflowMoves moves={summary.moves} />
      </CashflowSection>
    </main>
    </CashflowOverrideProvider>
  );
}
