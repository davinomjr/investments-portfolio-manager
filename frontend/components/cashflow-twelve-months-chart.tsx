"use client";

import { useEffect, useId, useLayoutEffect, useRef } from "react";
import { detailRows } from "@/lib/cashflow-twelve-months";
import { CLOSE_TEXT, formatMonthLong, SO_FAR_TEXT } from "@/lib/cashflow-format";
import {
  BAR_STEP_UNITS,
  BAR_UNITS,
  CHART_MIN_WIDTH_CLASS,
  COLUMN_INSET_UNITS,
  COLUMN_UNITS,
  CURRENT_MONTH_OPACITY_CLASS,
  HIT_TARGET_MIN_WIDTH_CLASS,
  PLOT_HEIGHT_CLASS,
  PLOT_UNITS,
  TOOLTIP_MARGIN_PX,
  TOOLTIP_WIDTH_CLASS,
  chartAccessibleName,
  chartBars,
  legendItems,
  placeTooltip,
  viewportRect,
  type ChartColumn,
} from "@/lib/cashflow-chart";
import { CARD_SOLID_BG_CLASS, DETAIL_INDENT_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { MonthSummary } from "@/lib/cashflow-types";
import { usePinnedDetail } from "@/lib/use-pinned-detail";

const CHART_LABEL_TEXT = "Income, spending and invested by month";
const DIALOG_LABEL_SUFFIX = "details";
const HIT_TARGET_FOCUS_CLASS = "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-clay";
const PLACEMENT_EVENTS = ["resize", "orientationchange"] as const;

type MonthChartProps = {
  months: MonthSummary[];
  // Called when a month is tapped here, so the table panel can close.
  onPin: () => void;
  // Each increment closes an open tooltip; the table uses it when its own month is tapped.
  dismissSignal: number;
};

export function CashflowTwelveMonthsChart({ months, onPin, dismissSignal }: MonthChartProps) {
  const id = useId();
  const tooltipId = `${id}-tooltip`;
  const scrollRef = useRef<HTMLDivElement>(null);
  const buttonRefs = useRef(new Map<string, HTMLButtonElement>());
  const lastTappedRef = useRef<string | null>(null);

  const restoreFocus = (key: string | null) => {
    if (key === null) return;
    buttonRefs.current.get(key)?.focus({ preventScroll: true });
  };

  // This instance keeps the default: a page scroll closes the floating tooltip,
  // which is fixed to the viewport and would otherwise drift from its month.
  const { pinned, tap, dismiss, containerRef } = usePinnedDetail({
    onEscape: () => restoreFocus(lastTappedRef.current),
  });

  // The latest months are the ones the reader needs first.
  useLayoutEffect(() => {
    const element = scrollRef.current;
    if (element !== null) element.scrollLeft = element.scrollWidth;
  }, []);

  useEffect(() => {
    if (dismissSignal > 0) dismiss();
  }, [dismissSignal, dismiss]);

  const handleTap = (key: string) => {
    lastTappedRef.current = key;
    onPin();
    tap(key);
  };

  const closeTooltip = (key: string) => {
    dismiss();
    restoreFocus(key);
  };

  const registerButton = (key: string, element: HTMLButtonElement | null) => {
    if (element === null) {
      buttonRefs.current.delete(key);
    } else {
      buttonRefs.current.set(key, element);
    }
  };

  const columns = chartBars(months);
  const pinnedMonth = months.find((month) => month.month === pinned) ?? null;
  const pinnedAnchor = pinned === null ? null : (buttonRefs.current.get(pinned) ?? null);

  return (
    <section ref={containerRef} aria-label={CHART_LABEL_TEXT} className="flex min-w-0 flex-col gap-3">
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-white/75">
        {legendItems().map((item) => (
          <li key={item.series} className="flex items-center gap-2">
            <span aria-hidden="true" className={`h-2.5 w-2.5 rounded-sm ${item.swatchClass}`} />
            {item.label}
          </li>
        ))}
      </ul>

      <div
        ref={scrollRef}
        className="min-w-0 overflow-x-auto"
        onScroll={pinned === null ? undefined : dismiss}
      >
        <div className={`flex flex-col gap-2 ${CHART_MIN_WIDTH_CLASS}`}>
          <div className={`relative ${PLOT_HEIGHT_CLASS} border-b border-white/15`}>
            <svg
              viewBox={`0 0 ${columns.length * COLUMN_UNITS} ${PLOT_UNITS}`}
              preserveAspectRatio="none"
              className="absolute inset-0 h-full w-full"
              aria-hidden="true"
              focusable="false"
            >
              {columns.map((column, columnIndex) =>
                column.bars.map((bar, barIndex) => {
                  const height = bar.fraction * PLOT_UNITS;
                  const x = columnIndex * COLUMN_UNITS + COLUMN_INSET_UNITS + barIndex * BAR_STEP_UNITS;
                  return (
                    <rect
                      key={`${column.month}-${bar.series}`}
                      x={x}
                      y={PLOT_UNITS - height}
                      width={BAR_UNITS}
                      height={height}
                      className={`${bar.fillClass} ${column.current ? CURRENT_MONTH_OPACITY_CLASS : ""}`}
                    />
                  );
                }),
              )}
            </svg>

            <div className="absolute inset-0 flex">
              {months.map((month) => {
                const expanded = pinned === month.month;
                return (
                  <button
                    key={month.month}
                    ref={(element) => registerButton(month.month, element)}
                    type="button"
                    aria-label={chartAccessibleName(month)}
                    aria-haspopup="dialog"
                    aria-expanded={expanded}
                    aria-controls={expanded ? tooltipId : undefined}
                    onClick={() => handleTap(month.month)}
                    className={`relative h-full flex-1 ${HIT_TARGET_MIN_WIDTH_CLASS} rounded-xl transition-colors ${HIT_TARGET_FOCUS_CLASS} ${
                      expanded ? "bg-white/15" : "hover:bg-white/5"
                    }`}
                  />
                );
              })}
            </div>
          </div>

          <div className="flex">
            {columns.map((column) => (
              <MonthLabel key={column.month} column={column} />
            ))}
          </div>
        </div>
      </div>

      {pinnedMonth !== null ? (
        <MonthTooltip
          key={pinnedMonth.month}
          month={pinnedMonth}
          id={tooltipId}
          anchor={pinnedAnchor}
          onClose={() => closeTooltip(pinnedMonth.month)}
        />
      ) : null}
    </section>
  );
}

function MonthLabel({ column }: { column: ChartColumn }) {
  return (
    <span
      className={`relative ${HIT_TARGET_MIN_WIDTH_CLASS} flex-1 whitespace-nowrap text-center text-xs ${MUTED_TEXT_CLASS} ${column.current ? "italic" : ""}`}
    >
      {column.label}
      {column.current ? <span className="sr-only"> {SO_FAR_TEXT}</span> : null}
    </span>
  );
}

// Rendered only while pinned and keyed by month, so each open starts from a
// fresh element. Position and caps are written to the element, not held in
// React state: React would not rewrite a cap it considers unchanged, so a stale
// maxHeight could survive a resize and spill past the viewport.
function MonthTooltip({
  month,
  id,
  anchor,
  onClose,
}: {
  month: MonthSummary;
  id: string;
  anchor: HTMLButtonElement | null;
  onClose: () => void;
}) {
  const dialogRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    if (dialog === null || anchor === null) return;

    const place = () => {
      // Clear the caps so the natural width is measured first.
      dialog.style.maxWidth = "";
      dialog.style.maxHeight = "";
      const naturalWidth = dialog.offsetWidth;
      const rect = anchor.getBoundingClientRect();
      const anchorRect = { left: rect.left, top: rect.top, width: rect.width, height: rect.height };
      const visual = window.visualViewport;
      const viewport = viewportRect({
        innerWidth: window.innerWidth,
        innerHeight: window.innerHeight,
        visualViewport: visual ? { left: visual.offsetLeft, top: visual.offsetTop, width: visual.width, height: visual.height } : null,
      });
      let result = placeTooltip({
        anchor: anchorRect,
        tooltip: { width: naturalWidth, height: dialog.offsetHeight },
        viewport,
        margin: TOOLTIP_MARGIN_PX,
      });
      // A width cap changes the wrapping, so the height is measured again under it.
      if (result.maxWidth !== null) {
        dialog.style.maxWidth = `${result.maxWidth}px`;
        result = placeTooltip({
          anchor: anchorRect,
          tooltip: { width: naturalWidth, height: dialog.offsetHeight },
          viewport,
          margin: TOOLTIP_MARGIN_PX,
        });
      }
      dialog.style.left = `${result.left}px`;
      dialog.style.top = `${result.top}px`;
      dialog.style.maxWidth = result.maxWidth === null ? "" : `${result.maxWidth}px`;
      dialog.style.maxHeight = result.maxHeight === null ? "" : `${result.maxHeight}px`;
      dialog.style.visibility = "visible";
    };

    place();
    for (const event of PLACEMENT_EVENTS) window.addEventListener(event, place);
    return () => {
      for (const event of PLACEMENT_EVENTS) window.removeEventListener(event, place);
    };
  }, [anchor]);

  const title = formatMonthLong(month.month);
  return (
    <div
      ref={dialogRef}
      id={id}
      role="dialog"
      aria-label={`${title} ${DIALOG_LABEL_SUFFIX}`}
      style={{ position: "fixed", left: 0, top: 0, visibility: "hidden", overflowY: "auto" }}
      className={`z-30 ${TOOLTIP_WIDTH_CLASS} rounded-2xl border border-white/15 ${CARD_SOLID_BG_CLASS} p-4 shadow-xl`}
    >
      <div className="flex min-w-0 items-center justify-between gap-3">
        <h3 className="min-w-0 break-words text-base font-semibold">{title}</h3>
        <button type="button" onClick={onClose} className="min-h-11 shrink-0 rounded-2xl border border-white/15 px-4 text-sm text-white/85">
          {CLOSE_TEXT}
        </button>
      </div>
      <ul className="mt-2 flex min-w-0 flex-col">
        {detailRows(month).map((line) => (
          <li
            key={line.key}
            className={`flex min-w-0 items-baseline justify-between gap-4 border-t border-white/10 py-2 text-sm first:border-t-0 ${
              line.depth === 1 ? DETAIL_INDENT_CLASS : ""
            } ${line.muted ? MUTED_TEXT_CLASS : ""}`}
          >
            <span className="min-w-0 break-words">{line.label}</span>
            <span className="whitespace-nowrap tabular-nums">{line.value}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}
