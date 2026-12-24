"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { CashflowBanner } from "@/components/cashflow-banner";
import { CashflowBills } from "@/components/cashflow-bills";
import { CashflowCategories } from "@/components/cashflow-categories";
import { CashflowCommitted } from "@/components/cashflow-committed";
import { CashflowHeader } from "@/components/cashflow-header";
import { CashflowLiquidity } from "@/components/cashflow-liquidity";
import { CashflowMonthReview } from "@/components/cashflow-month-review";
import { CashflowMoves } from "@/components/cashflow-moves";
import { CashflowOverrideProvider } from "@/components/cashflow-override-context";
import { PreviewGateProvider } from "@/components/cashflow-preview-gate";
import { CashflowReview } from "@/components/cashflow-review";
import { CashflowSection } from "@/components/cashflow-section";
import { CashflowThisMonth } from "@/components/cashflow-this-month";
import { CashflowTwelveMonths } from "@/components/cashflow-twelve-months";
import { CashflowRulesImportBanner } from "@/components/cashflow-rules-import-banner";
import { CashflowWarnings } from "@/components/cashflow-warnings";
import { fetchCashflowSummaryClient } from "@/lib/cashflow-client";
import { CashflowFetchError, STATUS_UNAUTHORIZED } from "@/lib/cashflow-messages";
import { createRequestGate, shouldAdoptInitial, withOverrideCategories } from "@/lib/cashflow-refresh";
import { pickerMonths } from "@/lib/cashflow-month-review";
import { REVIEW_SECTION_NUMBER, REVIEW_SECTION_TITLE } from "@/lib/cashflow-review";
import type { CashflowSummary } from "@/lib/cashflow-types";

const REFRESH_FAILED_TEXT = "Saved, but the totals could not be refreshed";
const RETRY_LABEL = "Retry";
// Above the side panel (z-50), so the message shows whatever is open.
const REFRESH_BANNER_CLASS =
  "fixed inset-x-4 top-4 z-[60] flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-rose-300/40 bg-[#2a2033] p-4 text-sm text-rose-100 shadow-lg md:left-auto md:right-6 md:w-[min(32rem,calc(100vw-3rem))]";
const RETRY_BUTTON_CLASS =
  "rounded-full border border-rose-200/50 px-3 py-1 text-sm text-rose-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white";

// The page renders from this state. A save re-reads the summary here, so every section gets the
// same fresh copy in one client render; the server page supplies only the first render.
export function CashflowLive({ initial, initialNow }: { initial: CashflowSummary; initialNow: string }) {
  const router = useRouter();
  const [summary, setSummary] = useState(initial);
  const [now, setNow] = useState(() => new Date(initialNow));
  const [refreshFailed, setRefreshFailed] = useState(false);
  // Only the newest re-read may apply; an older response, success or failure, is dropped.
  const gate = useRef(createRequestGate()).current;
  const categoryGate = useRef(createRequestGate()).current;
  // Set once a client re-read has applied; from then on the server props are older than the screen.
  const readApplied = useRef(false);

  // A late or cached server payload must not replace newer client data. When it is adopted, any
  // re-read still in flight is dropped too, so it cannot land on top of the server copy out of order.
  useEffect(() => {
    if (!shouldAdoptInitial(readApplied.current)) return;
    gate.invalidate();
    setSummary(initial);
    setNow(new Date(initialNow));
  }, [initial, initialNow, gate]);

  const read = useCallback(() => {
    const id = gate.next();
    setRefreshFailed(false);
    fetchCashflowSummaryClient()
      .then((next) => {
        if (!gate.isLatest(id)) return;
        readApplied.current = true;
        setSummary(next);
        setNow(new Date());
      })
      .catch((error: unknown) => {
        if (!gate.isLatest(id)) return;
        if (error instanceof CashflowFetchError && error.status === STATUS_UNAUTHORIZED) {
          router.replace("/login");
          return;
        }
        setRefreshFailed(true);
      });
  }, [gate, router]);

  // The router cache is invalidated too, so Back and Forward do not show the pre-save payload.
  const onSaved = useCallback(() => {
    read();
    router.refresh();
  }, [read, router]);

  // Re-reads the summary for a refused category name and keeps only its category lists. It has its own gate,
  // so it never cancels a post-save re-read in flight. A failure leaves the screen as it is.
  const refreshCategories = useCallback(() => {
    const id = categoryGate.next();
    return fetchCashflowSummaryClient()
      .then((next) => {
        if (!categoryGate.isLatest(id)) return;
        setSummary((previous) => withOverrideCategories(previous, next.override_categories));
      })
      .catch((error: unknown) => {
        if (error instanceof CashflowFetchError && error.status === STATUS_UNAUTHORIZED) router.replace("/login");
      });
  }, [categoryGate, router]);

  return (
    <CashflowOverrideProvider categories={summary.override_categories} onSaved={onSaved} onRefreshCategories={refreshCategories}>
      <PreviewGateProvider>
      <main className="mx-auto flex min-h-screen max-w-7xl flex-col gap-6 px-4 py-8 md:gap-8 md:px-10 md:py-10">
        {refreshFailed ? (
          <div role="alert" className={REFRESH_BANNER_CLASS}>
            <p className="min-w-0 break-words">{REFRESH_FAILED_TEXT}</p>
            <button type="button" onClick={read} className={RETRY_BUTTON_CLASS}>
              {RETRY_LABEL}
            </button>
          </div>
        ) : null}
        <CashflowHeader status={summary.status} now={now} review={summary.review} />
        <CashflowBanner status={summary.status} />
        <CashflowRulesImportBanner status={summary.rules_import} />
        <CashflowWarnings warnings={summary.warnings} investedUnreliable={summary.invested_unreliable} />
        <CashflowSection number={1} title="This Month So Far">
          <CashflowThisMonth thisMonth={summary.this_month} categoriesReport={summary.categories} />
        </CashflowSection>
        <CashflowSection number={2} title="Month Review">
          <CashflowMonthReview
            monthKeys={pickerMonths(summary.month_review, summary.months)}
            monthReview={summary.month_review}
            outputs={{
              average_monthly_spending_cents: summary.outputs.average_monthly_spending_cents,
              months_used: summary.outputs.months_used,
              months: summary.outputs.months,
            }}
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
      </PreviewGateProvider>
    </CashflowOverrideProvider>
  );
}
