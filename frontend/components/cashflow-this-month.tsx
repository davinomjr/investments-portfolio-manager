"use client";

import { useState } from "react";
import { CashflowDrilldown } from "@/components/cashflow-drilldown";
import { CashflowIncomePanel } from "@/components/cashflow-income-panel";
import { CashflowInvestedPanel } from "@/components/cashflow-invested-panel";
import { FigureButton } from "@/components/cashflow-panel-parts";
import { Money } from "@/components/money";
import { sectionTitleId } from "@/components/cashflow-section";
import type { DrilldownTarget, DrilldownTotals } from "@/lib/cashflow-drilldown";
import { incomeScopeOfThisMonth, incomeTotalsOf } from "@/lib/cashflow-income";
import { investedScopeOfThisMonth, investedTotals } from "@/lib/cashflow-invested";
import { HOVER_CELL_CLASS, HOVER_ROW_CLASS, MUTED_TEXT_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import { CARD_TITLE, categoryRowsOf, cardsOf, monthsUsedNote, thisMonthHeading, usualHeader } from "@/lib/cashflow-this-month";
import type { CategoriesReport, ThisMonth } from "@/lib/cashflow-types";

const NO_SPENDING_TEXT = "No spending yet this month.";
const SECTION_NUMBER = 1;

export function CashflowThisMonth({ thisMonth, categoriesReport }: { thisMonth: ThisMonth; categoriesReport: CategoriesReport }) {
  const [target, setTarget] = useState<DrilldownTarget | null>(null);
  const [investedOpen, setInvestedOpen] = useState(false);
  const [incomeOpen, setIncomeOpen] = useState(false);
  const cards = cardsOf(thisMonth);
  const categories = categoryRowsOf(thisMonth);
  const note = monthsUsedNote(thisMonth.months_used, thisMonth.day);
  // Null from an older API: the figure stays plain text and has no panel.
  const invested = investedTotals(thisMonth.invested_applied_cents, thisMonth.invested_redeemed_cents);
  const income = incomeTotalsOf(thisMonth);

  // The header total stops at today, so the list is cut to the same day.
  function openCategory(index: number) {
    setTarget({ category: thisMonth.categories[index].category, month: thisMonth.month, throughDay: thisMonth.day });
  }

  // Read from the current props on every render, so a refreshed summary updates an open header.
  function totalsFor(open: DrilldownTarget): DrilldownTotals {
    const row = thisMonth.categories.find((item) => item.category === open.category);
    const average = categoriesReport.categories.find((item) => item.category === open.category);
    return {
      monthTotalCents: row?.current_cents ?? 0,
      averageCents: average?.average_cents ?? null,
      monthsUsed: categoriesReport.months_used,
    };
  }

  return (
    <div className="flex min-w-0 flex-col gap-5">
      <div className="min-w-0">
        <h3 className="break-words text-lg font-semibold">{thisMonthHeading(thisMonth.month, thisMonth.day)}</h3>
        <p className={`mt-1 break-words text-sm ${MUTED_TEXT_CLASS}`}>{note}</p>
      </div>

      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        {cards.map((card) => (
          <div key={card.title} className="flex min-w-0 flex-col gap-2 rounded-2xl border border-white/10 bg-white/5 p-4">
            <p className={`break-words text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>{card.title}</p>
            <p className="break-words text-xl font-semibold leading-tight sm:text-2xl">
              {card.title === CARD_TITLE.INCOME && income !== null ? (
                <FigureButton title={card.title} value={card.value} onOpen={() => setIncomeOpen(true)} />
              ) : card.flows !== null && invested !== null ? (
                <FigureButton title={card.title} value={card.value} onOpen={() => setInvestedOpen(true)} />
              ) : card.valueMoney ? (
                <Money>{card.value}</Money>
              ) : (
                card.value
              )}
            </p>
            {card.flows !== null ? (
              <p className={`break-words text-xs ${MUTED_TEXT_CLASS}`}>
                Put in <Money>{card.flows.putIn}</Money> · Taken out <Money>{card.flows.takenOut}</Money>
              </p>
            ) : null}
            <p className={`break-words text-xs ${MUTED_TEXT_CLASS}`}>
              {card.usuallyMoney ? <Money>{card.usually}</Money> : card.usually}
            </p>
            <p className={`break-words text-sm font-semibold ${card.tone}`}>{card.delta}</p>
          </div>
        ))}
      </div>

      {categories.length === 0 ? (
        <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{NO_SPENDING_TEXT}</p>
      ) : (
        <div className="min-w-0 overflow-x-auto rounded-2xl border border-white/10">
          <table aria-labelledby={sectionTitleId(SECTION_NUMBER)} className="w-full text-left text-sm">
            <thead className={`text-xs uppercase tracking-[0.2em] ${MUTED_TEXT_CLASS}`}>
              <tr>
                <th scope="col" className="px-2 py-2 font-medium md:px-4 md:py-3">Category</th>
                <th scope="col" className="px-2 py-2 text-right font-medium md:px-4 md:py-3">So Far</th>
                <th scope="col" className="px-2 py-2 text-right font-medium md:px-4 md:py-3">{usualHeader(thisMonth.day)}</th>
                <th scope="col" className="px-2 py-2 text-right font-medium md:px-4 md:py-3">Diff</th>
              </tr>
            </thead>
            <tbody>
              {categories.map((row, index) => (
                <tr key={row.category} className={`border-t border-white/10 ${HOVER_ROW_CLASS}`}>
                  <td className={`break-words px-2 py-2 md:px-4 md:py-3 ${HOVER_CELL_CLASS}`}>
                    <button
                      type="button"
                      onClick={() => openCategory(index)}
                      className={`break-words ${TEXT_BUTTON_CLASS}`}
                    >
                      {row.category}
                    </button>
                  </td>
                  <td className={`whitespace-nowrap px-2 py-2 text-right text-sm tabular-nums md:px-4 md:py-3 ${HOVER_CELL_CLASS}`}>
                    {row.currentMoney ? <Money>{row.current}</Money> : row.current}
                  </td>
                  <td className={`whitespace-nowrap px-2 py-2 text-right text-sm tabular-nums md:px-4 md:py-3 ${HOVER_CELL_CLASS}`}>
                    {row.usualMoney ? <Money>{row.usual}</Money> : row.usual}
                  </td>
                  <td className={`whitespace-nowrap px-2 py-2 text-right text-sm font-semibold tabular-nums md:px-4 md:py-3 ${row.tone} ${HOVER_CELL_CLASS}`}>
                    {row.delta}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {target !== null ? (
        <CashflowDrilldown key={`${target.month}|${target.category}`} target={target} totals={totalsFor(target)} onClose={() => setTarget(null)} />
      ) : null}

      {incomeOpen && income !== null ? (
        <CashflowIncomePanel
          key={thisMonth.month}
          scope={incomeScopeOfThisMonth(thisMonth)}
          totals={income}
          onClose={() => setIncomeOpen(false)}
        />
      ) : null}

      {investedOpen && invested !== null ? (
        <CashflowInvestedPanel
          key={thisMonth.month}
          scope={investedScopeOfThisMonth(thisMonth)}
          totals={invested}
          onClose={() => setInvestedOpen(false)}
        />
      ) : null}
    </div>
  );
}
