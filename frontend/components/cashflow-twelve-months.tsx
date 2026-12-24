"use client";

import { useId, useRef, useState, type FocusEvent, type MouseEvent, type PointerEvent } from "react";
import { CLOSE_TEXT, formatMonthLong, SO_FAR_TEXT } from "@/lib/cashflow-format";
import { CashflowScroll } from "@/components/cashflow-scroll";
import { CARD_SOLID_BG_CLASS, CELL_BORDER_CLASS, DETAIL_INDENT_CLASS, HOVER_BUTTON_CLASS, HOVER_CELL_CLASS, HOVER_ROW_CLASS, MUTED_TEXT_CLASS, STICKY_EDGE_CLASS } from "@/lib/cashflow-style";
import { detailRows, monthColumns, tableRows, type MonthColumn, type TableRow } from "@/lib/cashflow-twelve-months";
import type { MonthSummary } from "@/lib/cashflow-types";
import { useFocusReturn } from "@/lib/use-focus-return";
import { usePinnedDetail } from "@/lib/use-pinned-detail";
import { CashflowSection, sectionTitleId } from "@/components/cashflow-section";
import { CashflowTwelveMonthsChart } from "@/components/cashflow-twelve-months-chart";
import { DetailLine } from "@/components/cashflow-detail-line";
import { PreviewBox } from "@/components/cashflow-floating-box";
import { useDetailOpenReport, usePreviewBlocked } from "@/components/cashflow-preview-gate";
import { Money } from "@/components/money";

const SECTION_NUMBER = 4;
const SECTION_TITLE = "12 Months";
const NO_MONTHS_TEXT = "No months yet.";
const LINE_HEADER_TEXT = "Line";

type CashflowTwelveMonthsProps = {
  months: MonthSummary[];
};

type CellHandlers = {
  onClick: (event: MouseEvent<HTMLTableCellElement>) => void;
  onPointerEnter: (event: PointerEvent<HTMLTableCellElement>) => void;
  onPointerLeave: () => void;
};

export function CashflowTwelveMonths({ months }: CashflowTwelveMonthsProps) {
  const panelId = useId();
  const titleId = `${panelId}-title`;
  const previewId = `${panelId}-preview`;
  const lastTappedRef = useRef<string | null>(null);
  const [chartDismissSignal, setChartDismissSignal] = useState(0);
  const [previewAnchor, setPreviewAnchor] = useState<HTMLElement | null>(null);
  const { registerButton, restoreFocus } = useFocusReturn();

  // The panel has its own Close button, an outside tap and Escape, so page
  // scroll must not close it: the panel sits below a table the reader scrolls.
  const { pinned, preview, tap, dismiss, previewOpenPointer, previewOpenFocus, previewClear, containerRef } = usePinnedDetail({
    dismissOnScroll: false,
    onEscape: () => restoreFocus(lastTappedRef.current),
    previewBlocked: usePreviewBlocked(panelId),
  });
  useDetailOpenReport(panelId, pinned !== null);

  const handleTap = (key: string) => {
    lastTappedRef.current = key;
    tap(key);
    setChartDismissSignal((signal) => signal + 1);
  };

  const closePanel = (key: string) => {
    dismiss();
    restoreFocus(key);
  };

  const openPointerPreview = (key: string, element: HTMLElement, pointerType: string) => {
    setPreviewAnchor(element);
    previewOpenPointer(key, element, pointerType);
  };

  const openFocusPreview = (key: string, element: HTMLElement) => {
    setPreviewAnchor(element);
    previewOpenFocus(key, element);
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
  const previewMonth = pinned === null ? months.find((month) => month.month === preview) ?? null : null;

  const cellHandlers = (month: string): CellHandlers => ({
    onClick: () => handleTap(month),
    onPointerEnter: (event) => openPointerPreview(month, event.currentTarget, event.pointerType),
    onPointerLeave: () => previewClear(month),
  });

  return (
    <CashflowSection number={SECTION_NUMBER} title={SECTION_TITLE}>
      <CashflowTwelveMonthsChart months={months} onPin={dismiss} dismissSignal={chartDismissSignal} />

      {/* The pin container holds only the table and its panel, so a chart tap is an outside tap here. */}
      <section ref={containerRef} className="flex min-w-0 flex-col gap-5">
        <CashflowScroll>
          <table aria-labelledby={sectionTitleId(SECTION_NUMBER)} className="w-full min-w-[48rem] border-separate border-spacing-0 text-sm tabular-nums">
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
                    describedBy={preview === column.month ? previewId : undefined}
                    panelId={panelId}
                    onTap={handleTap}
                    onOpenPointerPreview={openPointerPreview}
                    onOpenFocusPreview={openFocusPreview}
                    onClearPreview={previewClear}
                    registerButton={registerButton}
                  />
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <TwelveMonthRow key={row.key} row={row} columns={columns} cellHandlers={cellHandlers} />
              ))}
            </tbody>
          </table>
        </CashflowScroll>

        {pinnedMonth !== null ? (
          <PinnedPanel
            month={pinnedMonth}
            panelId={panelId}
            titleId={titleId}
            onClose={() => closePanel(pinnedMonth.month)}
          />
        ) : null}
      </section>

      {previewMonth !== null ? (
        <PreviewBox id={previewId} anchor={previewAnchor}>
          <h3 className="min-w-0 break-words text-base font-semibold">{formatMonthLong(previewMonth.month)}</h3>
          <ul className="mt-2 flex min-w-0 flex-col">
            {detailRows(previewMonth).map((line) => (
              <DetailLine key={line.key} line={line} money={line.money} />
            ))}
          </ul>
        </PreviewBox>
      ) : null}
    </CashflowSection>
  );
}

function MonthHeader({
  column,
  expanded,
  describedBy,
  panelId,
  onTap,
  onOpenPointerPreview,
  onOpenFocusPreview,
  onClearPreview,
  registerButton,
}: {
  column: MonthColumn;
  expanded: boolean;
  describedBy: string | undefined;
  panelId: string;
  onTap: (key: string) => void;
  onOpenPointerPreview: (key: string, element: HTMLElement, pointerType: string) => void;
  onOpenFocusPreview: (key: string, element: HTMLElement) => void;
  onClearPreview: (key: string) => void;
  registerButton: (key: string, element: HTMLButtonElement | null) => void;
}) {
  return (
    <th scope="col" className={`min-w-[5.5rem] p-0 align-bottom font-normal ${column.current ? "italic" : ""}`}>
      <button
        ref={(element) => registerButton(column.month, element)}
        type="button"
        aria-expanded={expanded}
        aria-controls={panelId}
        aria-describedby={describedBy}
        onClick={() => onTap(column.month)}
        onPointerEnter={(event: PointerEvent<HTMLButtonElement>) => onOpenPointerPreview(column.month, event.currentTarget, event.pointerType)}
        onPointerLeave={() => onClearPreview(column.month)}
        onFocus={(event: FocusEvent<HTMLButtonElement>) => onOpenFocusPreview(column.month, event.currentTarget)}
        onBlur={() => onClearPreview(column.month)}
        className={`flex min-h-11 w-full flex-col items-center justify-center gap-0.5 rounded-xl border px-2 py-1 transition-colors ${
          expanded ? "border-white/40 bg-white/15 text-white" : `border-transparent text-white/75 ${HOVER_BUTTON_CLASS}`
        }`}
      >
        <span className="whitespace-nowrap">{column.label}</span>
        {column.current ? <span className={`whitespace-nowrap text-[0.65rem] uppercase tracking-[0.15em] ${MUTED_TEXT_CLASS}`}>{SO_FAR_TEXT}</span> : null}
        {column.coverageNote !== null ? <span className="whitespace-nowrap text-[0.65rem] text-white/45">{column.coverageNote}</span> : null}
      </button>
    </th>
  );
}

// Body cells are not tab stops: the month headers already are, so keyboard focus
// reaches the same month's preview there. A cell tap or click opens the same detail.
function TwelveMonthRow({
  row,
  columns,
  cellHandlers,
}: {
  row: TableRow;
  columns: MonthColumn[];
  cellHandlers: (month: string) => CellHandlers;
}) {
  const mutedClass = row.muted ? MUTED_TEXT_CLASS : "";
  return (
    <tr className={HOVER_ROW_CLASS}>
      <th
        scope="row"
        className={`${STICKY_EDGE_CLASS} ${CARD_SOLID_BG_CLASS} ${CELL_BORDER_CLASS} px-3 py-2 text-left font-normal whitespace-nowrap ${row.depth === 1 ? DETAIL_INDENT_CLASS : ""} ${mutedClass}`}
      >
        {row.label}
      </th>
      {row.cells.map((cell, index) => (
        <td
          key={columns[index].month}
          {...cellHandlers(columns[index].month)}
          className={`whitespace-nowrap ${CELL_BORDER_CLASS} px-3 py-2 text-right ${HOVER_CELL_CLASS} ${columns[index].current ? "italic" : ""} ${mutedClass}`}
        >
          {cell.money ? <Money>{cell.text}</Money> : cell.text}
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
          className={`min-h-11 shrink-0 rounded-2xl border border-white/15 px-4 text-sm text-white/85 ${HOVER_BUTTON_CLASS}`}
        >
          {CLOSE_TEXT}
        </button>
      </div>
      <ul className="flex min-w-0 flex-col">
        {lines.map((line) => (
          <DetailLine key={line.key} line={line} money={line.money} />
        ))}
      </ul>
    </section>
  );
}
