"use client";

import { useId, useRef } from "react";
import { formatMonthLong } from "@/lib/cashflow-format";
import { CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS } from "@/lib/cashflow-style";
import { detailRows, monthColumns, tableRows, type DetailRow, type MonthColumn, type TableRow } from "@/lib/cashflow-twelve-months";
import { CLOSE_TEXT, DETAIL_INDENT_CLASS, SO_FAR_TEXT } from "@/lib/cashflow-chart";
import type { MonthSummary } from "@/lib/cashflow-types";
import { usePinnedDetail } from "@/lib/use-pinned-detail";
import { CashflowSection, sectionTitleId } from "@/components/cashflow-section";
import { CashflowTwelveMonthsChart } from "@/components/cashflow-twelve-months-chart";

const SECTION_NUMBER = 4;
const SECTION_TITLE = "12 Months";
const NO_MONTHS_TEXT = "No months yet.";
const LINE_HEADER_TEXT = "Line";
const INDENT_CLASS = DETAIL_INDENT_CLASS;

type CashflowTwelveMonthsProps = {
  months: MonthSummary[];
};

export function CashflowTwelveMonths({ months }: CashflowTwelveMonthsProps) {
  const panelId = useId();
  const titleId = `${panelId}-title`;
  const buttonRefs = useRef(new Map<string, HTMLButtonElement>());
  const lastTappedRef = useRef<string | null>(null);

  const restoreFocus = (key: string | null) => {
    if (key === null) return;
    buttonRefs.current.get(key)?.focus({ preventScroll: true });
  };

  // The panel has its own Close button, an outside tap and Escape, so page
  // scroll must not close it: the panel sits below a table the reader scrolls.
  const { pinned, tap, dismiss, containerRef } = usePinnedDetail({
    dismissOnScroll: false,
    onEscape: () => restoreFocus(lastTappedRef.current),
  });

  const handleTap = (key: string) => {
    lastTappedRef.current = key;
    tap(key);
  };

  const closePanel = (key: string) => {
    dismiss();
    restoreFocus(key);
  };

  if (months.length === 0) {
    return (
      <CashflowSection number={SECTION_NUMBER} title={SECTION_TITLE}>
        <p className={`break-words text-sm ${MUTED_TEXT_CLASS}`}>{NO_MONTHS_TEXT}</p>
      </CashflowSection>
    );
  }

  const columns = monthColumns(months);
  const rows = tableRows(months);
  const pinnedMonth = months.find((month) => month.month === pinned) ?? null;

  const registerButton = (key: string, element: HTMLButtonElement | null) => {
    if (element === null) {
      buttonRefs.current.delete(key);
    } else {
      buttonRefs.current.set(key, element);
    }
  };

  return (
    <CashflowSection number={SECTION_NUMBER} title={SECTION_TITLE} containerRef={containerRef}>
      <CashflowTwelveMonthsChart months={months} />

      <div className="min-w-0 overflow-x-auto">
        <table aria-labelledby={sectionTitleId(SECTION_NUMBER)} className="min-w-[48rem] border-separate border-spacing-0 text-sm tabular-nums">
          <thead>
            <tr>
              <th scope="col" className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} px-3 py-2 text-left font-normal ${MUTED_TEXT_CLASS}`}>
                <span className="sr-only">{LINE_HEADER_TEXT}</span>
              </th>
              {columns.map((column) => (
                <MonthHeader
                  key={column.month}
                  column={column}
                  expanded={pinned === column.month}
                  panelId={panelId}
                  onTap={handleTap}
                  registerButton={registerButton}
                />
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

      {pinnedMonth !== null ? (
        <PinnedPanel
          month={pinnedMonth}
          panelId={panelId}
          titleId={titleId}
          onClose={() => closePanel(pinnedMonth.month)}
        />
      ) : null}
    </CashflowSection>
  );
}

function MonthHeader({
  column,
  expanded,
  panelId,
  onTap,
  registerButton,
}: {
  column: MonthColumn;
  expanded: boolean;
  panelId: string;
  onTap: (key: string) => void;
  registerButton: (key: string, element: HTMLButtonElement | null) => void;
}) {
  return (
    <th scope="col" className={`min-w-[5.5rem] p-0 align-bottom font-normal ${column.current ? "italic" : ""}`}>
      <button
        ref={(element) => registerButton(column.month, element)}
        type="button"
        aria-expanded={expanded}
        aria-controls={panelId}
        onClick={() => onTap(column.month)}
        className={`flex min-h-11 w-full flex-col items-center justify-center gap-0.5 rounded-xl border px-2 py-1 transition-colors ${
          expanded ? "border-white/40 bg-white/15 text-white" : "border-transparent text-white/75 hover:bg-white/5"
        }`}
      >
        <span className="whitespace-nowrap">{column.label}</span>
        {column.current ? <span className={`whitespace-nowrap text-[0.65rem] uppercase tracking-[0.15em] ${MUTED_TEXT_CLASS}`}>{SO_FAR_TEXT}</span> : null}
        {column.coverageNote !== null ? <span className="whitespace-nowrap text-[0.65rem] text-white/45">{column.coverageNote}</span> : null}
      </button>
    </th>
  );
}

function TwelveMonthRow({ row, columns }: { row: TableRow; columns: MonthColumn[] }) {
  const mutedClass = row.muted ? MUTED_TEXT_CLASS : "";
  return (
    <tr>
      <th
        scope="row"
        className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left font-normal whitespace-nowrap ${row.depth === 1 ? INDENT_CLASS : ""} ${mutedClass}`}
      >
        {row.label}
      </th>
      {row.cells.map((cell, index) => (
        <td
          key={columns[index].month}
          className={`whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-right ${columns[index].current ? "italic" : ""} ${mutedClass}`}
        >
          {cell}
        </td>
      ))}
    </tr>
  );
}

function PinnedPanel({
  month,
  panelId,
  titleId,
  onClose,
}: {
  month: MonthSummary;
  panelId: string;
  titleId: string;
  onClose: () => void;
}) {
  const lines = detailRows(month);
  return (
    <section
      id={panelId}
      role="region"
      aria-labelledby={titleId}
      className="flex min-w-0 flex-col gap-3 rounded-2xl border border-white/10 bg-white/5 p-4"
    >
      <div className="flex min-w-0 items-center justify-between gap-3">
        <h3 id={titleId} className="min-w-0 break-words text-lg font-semibold">
          {formatMonthLong(month.month)}
        </h3>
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
      } ${line.muted ? MUTED_TEXT_CLASS : ""}`}
    >
      <span className="min-w-0 break-words">{line.label}</span>
      <span className="whitespace-nowrap tabular-nums">{line.value}</span>
    </li>
  );
}
