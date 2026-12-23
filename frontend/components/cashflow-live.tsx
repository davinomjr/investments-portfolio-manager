"use client";

import { useCallback, useEffect, useState } from "react";
import { CashflowBanner } from "@/components/cashflow-banner";
import { CashflowBills } from "@/components/cashflow-bills";
import { CashflowCategories } from "@/components/cashflow-categories";
import { CashflowCommitted } from "@/components/cashflow-committed";
import { CashflowHeader } from "@/components/cashflow-header";
import { CashflowLiquidity } from "@/components/cashflow-liquidity";
import { CashflowMonthReview } from "@/components/cashflow-month-review";
import { CashflowMoves } from "@/components/cashflow-moves";
import { CashflowOverrideProvider } from "@/components/cashflow-override-context";
import { CashflowReview } from "@/components/cashflow-review";
import { CashflowSection } from "@/components/cashflow-section";
import { CashflowThisMonth } from "@/components/cashflow-this-month";
import { CashflowTwelveMonths } from "@/components/cashflow-twelve-months";
import { CashflowWarnings } from "@/components/cashflow-warnings";
import { fetchCashflowSummaryClient } from "@/lib/cashflow-client";
import { CASHFLOW_LOAD_FAILED_MESSAGE } from "@/lib/cashflow-messages";
import { pickerMonths } from "@/lib/cashflow-month-review";
import { REVIEW_SECTION_NUMBER, REVIEW_SECTION_TITLE } from "@/lib/cashflow-review";
import type { CashflowSummary } from "@/lib/cashflow-types";

const REFRESH_ERROR_CLASS = "break-words rounded-2xl border border-rose-300/40 bg-rose-500/10 p-4 text-sm text-rose-100";

// The page renders from this state. A save re-reads the summary here, so every section gets the
// same fresh copy in one client render; the server page supplies only the first render.
export function CashflowLive({ initial, initialNow }: { initial: CashflowSummary; initialNow: string }) {
  const [summary, setSummary] = useState(initial);
  const [now, setNow] = useState(() => new Date(initialNow));
  const [refreshError, setRefreshError] = useState<string | null>(null);

  useEffect(() => {
    setSummary(initial);
    setNow(new Date(initialNow));
  }, [initial, initialNow]);

  const onSaved = useCallback(() => {
    fetchCashflowSummaryClient()
      .then((next) => {
        setSummary(next);
        setNow(new Date());
        setRefreshError(null);
      })
      .catch((error: unknown) => {
        setRefreshError(error instanceof Error && error.message !== "" ? error.message : CASHFLOW_LOAD_FAILED_MESSAGE);
      });
  }, []);

  return (
    <CashflowOverrideProvider categories={summary.override_categories} onSaved={onSaved}>
      <main className="mx-auto flex min-h-screen max-w-7xl flex-col gap-6 px-4 py-8 md:gap-8 md:px-10 md:py-10">
        {refreshError !== null ? (
          <p role="alert" className={REFRESH_ERROR_CLASS}>
            {refreshError}
          </p>
        ) : null}
        <CashflowHeader status={summary.status} now={now} review={summary.review} />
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
