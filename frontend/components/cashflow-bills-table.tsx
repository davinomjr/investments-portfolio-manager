"use client";

import { useState } from "react";
import { sectionTitleId } from "@/components/cashflow-section";
import { Money } from "@/components/money";
import { BILLS_SHOWN, type BillRow, splitBills } from "@/lib/cashflow-bills";
import { CashflowScroll } from "@/components/cashflow-scroll";
import { BODY_CELL_CLASS, CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, HEADER_CELL_CLASS, HOVER_BUTTON_CLASS, HOVER_CHIP_CLASS, HOVER_ROW_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS } from "@/lib/cashflow-style";

const SECTION_NUMBER = 8;
const CARD_HEADER = "Card";
const DUE_HEADER = "Due";
const TOTAL_HEADER = "Total";
const MATCH_HEADER = "Match";
const MATCH_TAG_CLASS = `inline-block rounded-full border border-white/25 px-2 py-0.5 text-xs text-white/75 ${HOVER_CHIP_CLASS}`;
const OLDER_ROWS_ID = `cashflow-section-${SECTION_NUMBER}-older-bills`;
const SHOW_OLDER_TEXT = "Show older";
const SHOW_FEWER_TEXT = "Show fewer";
// 44px is the minimum touch target.
const TOGGLE_BUTTON_CLASS =
  `min-h-11 rounded-full border border-white/20 bg-white/10 px-4 text-sm font-semibold text-white/80 transition ${HOVER_BUTTON_CLASS}`;

function BillRowCells({ row }: { row: BillRow }) {
  return (
    <tr className={HOVER_ROW_CLASS}>
      <th
        scope="row"
        className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left font-normal whitespace-nowrap`}
      >
        {row.card}
      </th>
      <td className={BODY_CELL_CLASS}>{row.due}</td>
      <td className={BODY_CELL_CLASS}>{row.totalMoney ? <Money>{row.total}</Money> : row.total}</td>
      <td className={BODY_CELL_CLASS}>
        <span className={MATCH_TAG_CLASS}>
          {row.match.symbol !== null ? <span aria-hidden="true">{row.match.symbol} </span> : null}
          {row.match.text}
          {row.match.amount !== null ? (
            <>
              {" "}
              {row.match.amount.money ? <Money>{row.match.amount.text}</Money> : row.match.amount.text}
            </>
          ) : null}
        </span>
      </td>
    </tr>
  );
}

export function CashflowBillsTable({ rows }: { rows: BillRow[] }) {
  const [expanded, setExpanded] = useState(false);
  const { shown, older } = splitBills(rows, BILLS_SHOWN);

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <CashflowScroll>
        <table aria-labelledby={sectionTitleId(SECTION_NUMBER)} className="w-full min-w-[24rem] border-separate border-spacing-0 text-sm tabular-nums">
          <thead>
            <tr>
              <th scope="col" className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`}>
                {CARD_HEADER}
              </th>
              <th scope="col" className={HEADER_CELL_CLASS}>
                {DUE_HEADER}
              </th>
              <th scope="col" className={HEADER_CELL_CLASS}>
                {TOTAL_HEADER}
              </th>
              <th scope="col" className={HEADER_CELL_CLASS}>
                {MATCH_HEADER}
              </th>
            </tr>
          </thead>
          <tbody>
            {shown.map((row) => (
              <BillRowCells key={row.key} row={row} />
            ))}
          </tbody>
          <tbody id={OLDER_ROWS_ID}>{expanded ? older.map((row) => <BillRowCells key={row.key} row={row} />) : null}</tbody>
        </table>
      </CashflowScroll>
      {older.length > 0 ? (
        <button
          type="button"
          onClick={() => setExpanded((value) => !value)}
          aria-expanded={expanded}
          aria-controls={OLDER_ROWS_ID}
          className={`self-start ${TOGGLE_BUTTON_CLASS}`}
        >
          {expanded ? SHOW_FEWER_TEXT : `${SHOW_OLDER_TEXT} (${older.length})`}
        </button>
      ) : null}
    </div>
  );
}
