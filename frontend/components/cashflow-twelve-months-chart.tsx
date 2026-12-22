"use client";

import { useId, useLayoutEffect, useRef, useState } from "react";
import { detailRows } from "@/lib/cashflow-twelve-months";
import { formatMonthLong } from "@/lib/cashflow-format";
import {
  BAR_STEP_UNITS,
  BAR_UNITS,
  CHART_MIN_WIDTH_CLASS,
  CLOSE_TEXT,
  DETAIL_INDENT_CLASS,
  COLUMN_INSET_UNITS,
  COLUMN_UNITS,
  CURRENT_MONTH_OPACITY_CLASS,
  HIT_TARGET_MIN_WIDTH_CLASS,
  PLOT_HEIGHT_CLASS,
  PLOT_UNITS,
  SO_FAR_TEXT,
  TOOLTIP_MARGIN_PX,
  TOOLTIP_WIDTH_CLASS,
  chartAccessibleName,
  chartBars,
  legendItems,
  placeTooltip,
  type ChartColumn,
  type TooltipPlacement,
} from "@/lib/cashflow-chart";
import { CARD_SOLID_BG_CLASS, MUTED_TEXT_CLASS } from "@/lib/cashflow-style";
import type { MonthSummary } from "@/lib/cashflow-types";
import { usePinnedDetail } from "@/lib/use-pinned-detail";

const CHART_LABEL_TEXT = "Income, spending and invested by month";
const DIALOG_LABEL_SUFFIX = "details";

type MonthChartProps = {
  months: MonthSummary[];
};

export function CashflowTwelveMonthsChart({ months }: MonthChartProps) {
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

  const handleTap = (key: string) => {
    lastTappedRef.current = key;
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

      <div ref={scrollRef} className="min-w-0 overflow-x-auto">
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
                    aria-expanded={expanded}
                    aria-controls={expanded ? tooltipId : undefined}
                    onClick={() => handleTap(month.month)}
                    className={`relative h-full flex-1 ${HIT_TARGET_MIN_WIDTH_CLASS} rounded-xl transition-colors ${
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
      className={`min-w-11 flex-1 whitespace-nowrap text-center text-xs ${MUTED_TEXT_CLASS} ${column.current ? "italic" : ""}`}
    >
      {column.label}
      {column.current ? <span className="sr-only"> {SO_FAR_TEXT}</span> : null}
    </span>
  );
}

// Rendered only while pinned and keyed by month, so each open measures fresh
// instead of reusing the previous month's maxHeight.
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
  const [placement, setPlacement] = useState<TooltipPlacement | null>(null);

  useLayoutEffect(() => {
    const place = () => {
      const dialog = dialogRef.current;
      if (dialog === null || anchor === null) return;
      // A previous maxHeight would cap the measured height, so measure without it.
      dialog.style.maxHeight = "";
      const rect = anchor.getBoundingClientRect();
      const visual = window.visualViewport;
      setPlacement(
        placeTooltip({
          anchor: { left: rect.left, top: rect.top, width: rect.width, height: rect.height },
          tooltip: { width: dialog.offsetWidth, height: dialog.offsetHeight },
          viewport: { width: visual?.width ?? window.innerWidth, height: visual?.height ?? window.innerHeight },
          margin: TOOLTIP_MARGIN_PX,
        }),
      );
    };
    place();
    window.addEventListener("resize", place);
    return () => window.removeEventListener("resize", place);
  }, [anchor]);

  const title = formatMonthLong(month.month);
  return (
    <div
      ref={dialogRef}
      id={id}
      role="dialog"
      aria-label={`${title} ${DIALOG_LABEL_SUFFIX}`}
      style={{
        position: "fixed",
        left: placement?.left ?? 0,
        top: placement?.top ?? 0,
        maxHeight: placement?.maxHeight ?? undefined,
        overflowY: "auto",
        visibility: placement === null ? "hidden" : "visible",
      }}
      className={`z-30 ${TOOLTIP_WIDTH_CLASS} max-w-[calc(100vw-1rem)] rounded-2xl border border-white/15 ${CARD_SOLID_BG_CLASS} p-4 shadow-xl`}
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
