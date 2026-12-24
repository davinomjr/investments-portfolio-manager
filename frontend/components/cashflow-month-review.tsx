"use client";

import { useState, type ReactNode } from "react";
import { CashflowIncomePanel } from "@/components/cashflow-income-panel";
import { CashflowInvestedPanel } from "@/components/cashflow-invested-panel";
import { FigureButton } from "@/components/cashflow-panel-parts";
import { Money } from "@/components/money";
import { formatMonthLong } from "@/lib/cashflow-format";
import { reviewIncomeTotals } from "@/lib/cashflow-income";
import { MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import {
  REVIEW_CARD_TITLE,
  defaultMonth,
  incomeRows,
  reviewCards,
  reviewInvestedTotals,
  splitNote,
  splitRows,
  type MonthReviewLiquidity,
  type MonthReviewOutputs,
  type ReviewRow,
} from "@/lib/cashflow-month-review";
import type { MonthReview } from "@/lib/cashflow-types";

const NO_FULL_MONTHS_TEXT = "No full months yet.";
const NO_DATA_TEXT = "No data for this month.";
const MONTH_SELECT_ID = "cashflow-month-review-month";
const INCOME_TITLE = "Income";
const SPLIT_TITLE = "Where The Money Went";
const MONTH_LABEL = "Month";

type CashflowMonthReviewProps = {
  monthKeys: string[];
  monthReview: Record<string, MonthReview>;
  outputs: MonthReviewOutputs;
  liquidity: MonthReviewLiquidity;
};

export function CashflowMonthReview({ monthKeys, monthReview, outputs, liquidity }: CashflowMonthReviewProps) {
  const [selected, setSelected] = useState<string | null>(defaultMonth(monthKeys));

  if (monthKeys.length === 0) {
    return <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{NO_FULL_MONTHS_TEXT}</p>;
  }

  const month = selected !== null && monthKeys.includes(selected) ? selected : monthKeys[0];
  const review = monthReview[month];

  return (
    <div className="flex min-w-0 flex-col gap-5">
      <div className="flex min-w-0 flex-col gap-2">
        <label htmlFor={MONTH_SELECT_ID} className={`text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>
          {MONTH_LABEL}
        </label>
        <select
          id={MONTH_SELECT_ID}
          value={month}
          onChange={(event) => setSelected(event.target.value)}
          className="min-h-11 w-full min-w-0 rounded-2xl border border-white/15 bg-white/5 px-4 py-2 text-base text-white sm:w-80"
        >
          {monthKeys.map((option) => (
            <option key={option} value={option} className="bg-ink">
              {formatMonthLong(option)}
            </option>
          ))}
        </select>
      </div>

      {review === undefined ? (
        <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{NO_DATA_TEXT}</p>
      ) : (
        <MonthReviewBody key={month} month={month} review={review} outputs={outputs} liquidity={liquidity} />
      )}
    </div>
  );
}

function MonthReviewBody({
  month,
  review,
  outputs,
  liquidity,
}: {
  month: string;
  review: MonthReview;
  outputs: MonthReviewOutputs;
  liquidity: MonthReviewLiquidity;
}) {
  const [investedOpen, setInvestedOpen] = useState(false);
  const [incomeOpen, setIncomeOpen] = useState(false);
  const cards = reviewCards(review, outputs, liquidity);
  // Null when the month's outputs lack the fields: the figure stays plain text and has no panel.
  const invested = reviewInvestedTotals(outputs, month);
  // Null when an income line is missing: the Total stays plain text and has no panel.
  const income = reviewIncomeTotals(review.income);

  return (
    <>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
        {cards.map((card) => (
          <article key={card.title} className="flex min-w-0 flex-col gap-2 rounded-2xl border border-white/10 bg-white/5 p-4">
            <p className={`break-words text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>{card.title}</p>
            <p className="break-words text-xl font-semibold leading-tight sm:text-2xl">
              {card.title === REVIEW_CARD_TITLE.INVESTED && invested !== null ? (
                <FigureButton title={card.title} value={card.value} onOpen={() => setInvestedOpen(true)} />
              ) : card.valueMoney ? (
                <Money>{card.value}</Money>
              ) : (
                card.value
              )}
            </p>
            {card.detail !== null ? <p className={`break-words text-xs ${MUTED_TEXT_CLASS}`}>{card.detail}</p> : null}
          </article>
        ))}
      </div>

      <div className="grid gap-3 md:grid-cols-2">
        <ReviewPanel title={INCOME_TITLE}>
          <ReviewRowList rows={incomeRows(review, income !== null)} onOpen={() => setIncomeOpen(true)} />
        </ReviewPanel>
        <ReviewPanel title={SPLIT_TITLE}>
          <ReviewRowList rows={splitRows(review)} />
          <p className={`break-words text-xs ${MUTED_TEXT_CLASS}`}>{splitNote(review.split)}</p>
        </ReviewPanel>
      </div>

      {investedOpen && invested !== null ? (
        <CashflowInvestedPanel key={month} scope={{ month }} totals={invested} onClose={() => setInvestedOpen(false)} />
      ) : null}

      {incomeOpen && income !== null ? (
        <CashflowIncomePanel key={month} scope={{ month }} totals={income} onClose={() => setIncomeOpen(false)} />
      ) : null}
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

// A row with open shows its figure as a button when onOpen is given.
function ReviewRowList({ rows, onOpen }: { rows: ReviewRow[]; onOpen?: () => void }) {
  return (
    <ul className="flex min-w-0 flex-col">
      {rows.map((row) => (
        <li
          key={row.label}
          className={`flex min-w-0 items-baseline justify-between gap-4 border-t border-white/10 py-2 text-sm first:border-t-0 ${
            row.muted ? MUTED_TEXT_CLASS : ""
          }`}
        >
          <span className={`min-w-0 break-words ${row.strong ? "font-semibold" : ""}`}>{row.label}</span>
          <span className={`whitespace-nowrap tabular-nums ${row.strong ? "font-semibold" : ""}`}>
            {row.open && onOpen ? (
              <FigureButton title={row.label} value={row.value} onOpen={onOpen} />
            ) : row.money ? (
              <Money>{row.value}</Money>
            ) : (
              row.value
            )}
          </span>
        </li>
      ))}
    </ul>
  );
}
