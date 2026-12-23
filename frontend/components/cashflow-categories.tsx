"use client";

import { useState } from "react";
import { biggestIncreases, categoryColumns, categoryRows, monthsUsedNote } from "@/lib/cashflow-categories";
import { CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, HEADER_CELL_CLASS, HOVER_CELL_CLASS, HOVER_CHIP_CLASS, HOVER_ROW_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS, TEXT_BUTTON_CLASS } from "@/lib/cashflow-style";
import type { CategoriesReport } from "@/lib/cashflow-types";
import type { DrilldownTarget, DrilldownTotals } from "@/lib/cashflow-drilldown";
import { sectionTitleId } from "@/components/cashflow-section";
import { CashflowDrilldown } from "@/components/cashflow-drilldown";
import { Money } from "@/components/money";

const SECTION_NUMBER = 5;
const EMPTY_TEXT = "No spending in the last full months.";
const INCREASES_TITLE = "Biggest Increases";
const CATEGORY_HEADER = "Category";
const AVERAGE_HEADER = "Average";
const LAST_MONTH_HEADER = "Last Month";
const MUTED_NOTE_CLASS = `break-words text-sm ${MUTED_TEXT_CLASS}`;
const NUMBER_CELL_CLASS = `whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-right ${HOVER_CELL_CLASS}`;
const LABEL_CELL_CLASS = `${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left font-normal whitespace-nowrap`;

export function CashflowCategories({ categories }: { categories: CategoriesReport }) {
  const [target, setTarget] = useState<DrilldownTarget | null>(null);

  if (categories.categories.length === 0) {
    return <p className={MUTED_NOTE_CLASS}>{EMPTY_TEXT}</p>;
  }

  const note = monthsUsedNote(categories.months_used);
  const increases = biggestIncreases(categories);
  const columns = categoryColumns(categories);
  const rows = categoryRows(categories);
  const lastMonth = categories.months[categories.months.length - 1];

  function openCell(categoryIndex: number, month: string) {
    const source = categories.categories[categoryIndex];
    const cell = source.months.find((item) => item.month === month);
    if (cell === undefined) return;
    setTarget({ category: source.category, month });
  }

  // Read from the current props on every render, so a refreshed summary updates an open header.
  function totalsFor(open: DrilldownTarget): DrilldownTotals {
    const source = categories.categories.find((item) => item.category === open.category);
    const cell = source?.months.find((item) => item.month === open.month);
    return {
      monthTotalCents: cell?.cents ?? 0,
      averageCents: source?.average_cents ?? null,
      monthsUsed: categories.months_used,
    };
  }

  return (
    <>
      {note !== null ? <p className={MUTED_NOTE_CLASS}>{note}</p> : null}

      {increases.length > 0 ? (
        <div className="flex min-w-0 flex-col gap-2">
          <h3 className="text-sm font-medium text-white/85">{INCREASES_TITLE}</h3>
          <ul className="flex min-w-0 flex-wrap gap-2">
            {increases.map((item) => (
              <li key={item.category} className={`min-w-0 break-words rounded-2xl border border-white/15 px-3 py-2 text-sm ${HOVER_CHIP_CLASS}`}>
                <span className="font-medium">{item.category}</span>{" "}
                <span className={MUTED_TEXT_CLASS}>
                  {item.amountMoney ? <Money>{item.amount}</Money> : item.amount}
                  {item.suffix}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      <div className="min-w-0 overflow-x-auto">
        <table aria-labelledby={sectionTitleId(SECTION_NUMBER)} className="w-full min-w-[36rem] border-separate border-spacing-0 text-sm tabular-nums">
          <thead>
            <tr>
              <th scope="col" className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`}>
                {CATEGORY_HEADER}
              </th>
              {columns.map((column) => (
                <th key={column.month} scope="col" className={HEADER_CELL_CLASS}>
                  {column.label}
                </th>
              ))}
              <th scope="col" className={HEADER_CELL_CLASS}>
                {AVERAGE_HEADER}
              </th>
              <th scope="col" className={HEADER_CELL_CLASS}>
                {LAST_MONTH_HEADER}
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((row, categoryIndex) => (
              <tr key={row.key} className={HOVER_ROW_CLASS}>
                <th scope="row" className={LABEL_CELL_CLASS}>
                  <button
                    type="button"
                    onClick={() => openCell(categoryIndex, lastMonth)}
                    className={TEXT_BUTTON_CLASS}
                  >
                    {row.name}
                  </button>
                </th>
                {row.cells.map((cell) => (
                  <td key={cell.month} className={`${NUMBER_CELL_CLASS} ${cell.tone}`}>
                    <button
                      type="button"
                      onClick={() => openCell(categoryIndex, cell.month)}
                      className={`${TEXT_BUTTON_CLASS} tabular-nums`}
                    >
                      {cell.money ? <Money>{cell.text}</Money> : cell.text}
                    </button>
                  </td>
                ))}
                <td className={NUMBER_CELL_CLASS}>{row.average.money ? <Money>{row.average.text}</Money> : row.average.text}</td>
                <td className={`${NUMBER_CELL_CLASS} ${row.last.tone}`}>{row.last.text}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {target !== null ? (
        <CashflowDrilldown key={`${target.month}|${target.category}`} target={target} totals={totalsFor(target)} onClose={() => setTarget(null)} />
      ) : null}
    </>
  );
}
