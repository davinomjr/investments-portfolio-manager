"use client";

import { formatMonthLong } from "@/lib/cashflow-format";
import { detailRows, monthColumns, tableRows, type DetailRow, type MonthColumn, type TableRow } from "@/lib/cashflow-twelve-months";
import type { MonthSummary } from "@/lib/cashflow-types";
import { usePinnedDetail } from "@/lib/use-pinned-detail";
import { CashflowSection } from "@/components/cashflow-section";

const SECTION_NUMBER = 4;
const SECTION_TITLE = "12 Months";
const NO_MONTHS_TEXT = "No months yet.";
const CLOSE_TEXT = "Close";
const SO_FAR_TEXT = "so far";
const LINE_HEADER_TEXT = "Line";
const INDENT_CLASS = "pl-6";

type CashflowTwelveMonthsProps = {
  months: MonthSummary[];
};

export function CashflowTwelveMonths({ months }: CashflowTwelveMonthsProps) {
  const { pinned, tap, dismiss, containerRef } = usePinnedDetail();

  if (months.length === 0) {
    return (
      <CashflowSection number={SECTION_NUMBER} title={SECTION_TITLE} containerRef={containerRef}>
        <p className="break-words text-sm text-white/55">{NO_MONTHS_TEXT}</p>
      </CashflowSection>
    );
  }

  const columns = monthColumns(months);
  const rows = tableRows(months);
  const pinnedMonth = months.find((month) => month.month === pinned) ?? null;

  return (
    <CashflowSection number={SECTION_NUMBER} title={SECTION_TITLE} containerRef={containerRef}>
      <div className="min-w-0 overflow-x-auto">
        <table className="min-w-[48rem] border-separate border-spacing-0 text-sm tabular-nums">
          <thead>
            <tr>
              <th scope="col" className="sticky left-0 z-10 bg-ink px-3 py-2 text-left font-normal text-white/55">
                <span className="sr-only">{LINE_HEADER_TEXT}</span>
              </th>
              {columns.map((column) => (
                <MonthHeader key={column.month} column={column} pressed={pinned === column.month} onTap={tap} />
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <TwelveMonthRow key={row.key} row={row} columns={columns} />
            ))}
          </tbody>
        </table>
      </div>

      {pinnedMonth !== null ? <PinnedPanel month={pinnedMonth} onClose={dismiss} /> : null}
    </CashflowSection>
  );
}

function MonthHeader({ column, pressed, onTap }: { column: MonthColumn; pressed: boolean; onTap: (key: string) => void }) {
  return (
    <th scope="col" className={`min-w-[5.5rem] p-0 align-bottom font-normal ${column.current ? "italic" : ""}`}>
      <button
        type="button"
        aria-pressed={pressed}
        onClick={() => onTap(column.month)}
        className={`flex min-h-11 w-full flex-col items-center justify-center gap-0.5 rounded-xl border px-2 py-1 transition-colors ${
          pressed ? "border-white/40 bg-white/15 text-white" : "border-transparent text-white/75 hover:bg-white/5"
        }`}
      >
        <span className="whitespace-nowrap">{column.label}</span>
        {column.current ? <span className="whitespace-nowrap text-[0.65rem] uppercase tracking-[0.15em] text-white/55">{SO_FAR_TEXT}</span> : null}
        {column.coverageNote !== null ? <span className="whitespace-nowrap text-[0.65rem] text-white/45">{column.coverageNote}</span> : null}
      </button>
    </th>
  );
}

function TwelveMonthRow({ row, columns }: { row: TableRow; columns: MonthColumn[] }) {
  const mutedClass = row.muted ? "text-white/55" : "";
  return (
    <tr>
      <th
        scope="row"
        className={`sticky left-0 z-10 bg-ink px-3 py-2 text-left font-normal whitespace-nowrap ${row.depth === 1 ? INDENT_CLASS : ""} ${mutedClass}`}
      >
        {row.label}
      </th>
      {row.cells.map((cell, index) => (
        <td
          key={columns[index].month}
          className={`whitespace-nowrap border-t border-white/10 px-3 py-2 text-right ${columns[index].current ? "italic" : ""} ${mutedClass}`}
        >
          {cell}
        </td>
      ))}
    </tr>
  );
}

function PinnedPanel({ month, onClose }: { month: MonthSummary; onClose: () => void }) {
  const lines = detailRows(month);
  return (
    <section className="flex min-w-0 flex-col gap-3 rounded-2xl border border-white/10 bg-white/5 p-4">
      <div className="flex min-w-0 items-center justify-between gap-3">
        <h3 className="min-w-0 break-words text-lg font-semibold">{formatMonthLong(month.month)}</h3>
        <button
          type="button"
          onClick={onClose}
          className="min-h-11 shrink-0 rounded-2xl border border-white/15 px-4 text-sm text-white/85"
        >
          {CLOSE_TEXT}
        </button>
      </div>
      <ul className="flex min-w-0 flex-col">
        {lines.map((line) => (
          <DetailLine key={line.key} line={line} />
        ))}
      </ul>
    </section>
  );
}

function DetailLine({ line }: { line: DetailRow }) {
  return (
    <li
      className={`flex min-w-0 items-baseline justify-between gap-4 border-t border-white/10 py-2 text-sm first:border-t-0 ${
        line.depth === 1 ? INDENT_CLASS : ""
      } ${line.muted ? "text-white/55" : ""}`}
    >
      <span className="min-w-0 break-words">{line.label}</span>
      <span className="whitespace-nowrap tabular-nums">{line.value}</span>
    </li>
  );
}
