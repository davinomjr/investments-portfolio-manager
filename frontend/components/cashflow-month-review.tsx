"use client";

import { useState, type ReactNode } from "react";
import { formatMonthLong } from "@/lib/cashflow-format";
import {
  defaultMonth,
  incomeRows,
  pickerMonths,
  reviewCards,
  splitAddsUp,
  splitRows,
  type MonthReviewLiquidity,
  type MonthReviewOutputs,
  type ReviewRow,
} from "@/lib/cashflow-month-review";
import type { MonthReview, MonthSummary } from "@/lib/cashflow-types";

const NO_FULL_MONTHS_TEXT = "No full months yet.";
const NO_DATA_TEXT = "No data for this month.";
const SPLIT_SUM_TEXT = "The three lines always add up to the surplus.";
const MONTH_SELECT_ID = "cashflow-month-review-month";
const INCOME_TITLE = "Income";
const SPLIT_TITLE = "Where The Surplus Went";
const MONTH_LABEL = "Month";

type CashflowMonthReviewProps = {
  months: MonthSummary[];
  monthReview: Record<string, MonthReview>;
  outputs: MonthReviewOutputs;
  liquidity: MonthReviewLiquidity;
};

export function CashflowMonthReview({ months, monthReview, outputs, liquidity }: CashflowMonthReviewProps) {
  const [selected, setSelected] = useState<string | null>(defaultMonth(months));
  const options = pickerMonths(months);

  if (options.length === 0) {
    return <p className="break-words text-sm text-white/55">{NO_FULL_MONTHS_TEXT}</p>;
  }

  const month = selected !== null && options.includes(selected) ? selected : options[0];
  const review = monthReview[month];

  return (
    <div className="flex min-w-0 flex-col gap-5">
      <div className="flex min-w-0 flex-col gap-2">
        <label htmlFor={MONTH_SELECT_ID} className="text-xs uppercase tracking-[0.2em] text-white/55">
          {MONTH_LABEL}
        </label>
        <select
          id={MONTH_SELECT_ID}
          value={month}
          onChange={(event) => setSelected(event.target.value)}
          className="min-h-11 w-full min-w-0 rounded-2xl border border-white/15 bg-white/5 px-4 py-2 text-base text-white sm:w-80"
        >
          {options.map((option) => (
            <option key={option} value={option} className="bg-ink">
              {formatMonthLong(option)}
            </option>
          ))}
        </select>
      </div>

      {review === undefined ? (
        <p className="break-words text-sm text-white/55">{NO_DATA_TEXT}</p>
      ) : (
        <MonthReviewBody review={review} outputs={outputs} liquidity={liquidity} />
      )}
    </div>
  );
}

function MonthReviewBody({ review, outputs, liquidity }: { review: MonthReview; outputs: MonthReviewOutputs; liquidity: MonthReviewLiquidity }) {
  const cards = reviewCards(review, outputs, liquidity);

  return (
    <>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
        {cards.map((card) => (
          <article key={card.title} className="flex min-w-0 flex-col gap-2 rounded-2xl border border-white/10 bg-white/5 p-4">
            <p className="break-words text-xs uppercase tracking-[0.2em] text-white/55">{card.title}</p>
            <p className="break-words text-2xl font-semibold leading-tight">{card.value}</p>
            {card.detail !== null ? <p className="break-words text-xs text-white/55">{card.detail}</p> : null}
          </article>
        ))}
      </div>

      <div className="grid gap-3 md:grid-cols-2">
        <ReviewPanel title={INCOME_TITLE}>
          <ReviewRowList rows={incomeRows(review)} />
        </ReviewPanel>
        <ReviewPanel title={SPLIT_TITLE}>
          <ReviewRowList rows={splitRows(review)} />
          {splitAddsUp(review.split) ? <p className="break-words text-xs text-white/55">{SPLIT_SUM_TEXT}</p> : null}
        </ReviewPanel>
      </div>
    </>
  );
}

function ReviewPanel({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex min-w-0 flex-col gap-3 rounded-2xl border border-white/10 bg-white/5 p-4">
      <h3 className="break-words text-lg font-semibold">{title}</h3>
      {children}
    </section>
  );
}

function ReviewRowList({ rows }: { rows: ReviewRow[] }) {
  return (
    <ul className="flex min-w-0 flex-col">
      {rows.map((row) => (
        <li
          key={row.label}
          className={`flex min-w-0 items-baseline justify-between gap-4 border-t border-white/10 py-2 text-sm first:border-t-0 ${
            row.muted ? "text-white/55" : ""
          }`}
        >
          <span className={`min-w-0 break-words ${row.strong ? "font-semibold" : ""}`}>{row.label}</span>
          <span className={`whitespace-nowrap tabular-nums ${row.strong ? "font-semibold" : ""}`}>{row.value}</span>
        </li>
      ))}
    </ul>
  );
}
