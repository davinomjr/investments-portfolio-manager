import { formatBrl, formatMonthLong, SO_FAR_TEXT, shortLabel } from "./cashflow-format";
import type { MonthSummary } from "./cashflow-types";

// Sky, amber and violet keep the series apart from the green and red that mean
// good and bad elsewhere on the page.
export const CHART_SERIES = {
  INCOME: "income",
  SPENDING: "spending",
  INVESTED: "invested",
} as const;
export type ChartSeries = (typeof CHART_SERIES)[keyof typeof CHART_SERIES];

export const CHART_MIN_WIDTH_CLASS = "min-w-[34rem]";
export const PLOT_HEIGHT_CLASS = "h-40";
export const CURRENT_MONTH_OPACITY_CLASS = "opacity-50";
export const HIT_TARGET_MIN_WIDTH_CLASS = "min-w-11";
export const TOOLTIP_WIDTH_CLASS = "w-64";

// Plot geometry in SVG units. The viewBox is stretched to the plot box, so these
// only fix the proportions between bars and gaps.
export const PLOT_UNITS = 100;
export const COLUMN_UNITS = 100;
export const COLUMN_INSET_UNITS = 10;
export const BAR_UNITS = 24;
export const BAR_STEP_UNITS = 28;

export const TOOLTIP_MARGIN_PX = 8;

type SeriesDefinition = {
  key: ChartSeries;
  label: string;
  fillClass: string;
  swatchClass: string;
  read: (month: MonthSummary) => number;
};

const SERIES_DEFINITIONS: SeriesDefinition[] = [
  { key: CHART_SERIES.INCOME, label: "Income", fillClass: "fill-sky-300/80", swatchClass: "bg-sky-300/80", read: (m) => m.income_cents },
  { key: CHART_SERIES.SPENDING, label: "Spending", fillClass: "fill-amber-300/80", swatchClass: "bg-amber-300/80", read: (m) => m.spending_cents },
  { key: CHART_SERIES.INVESTED, label: "Invested", fillClass: "fill-violet-300/80", swatchClass: "bg-violet-300/80", read: (m) => m.invested_net_cents },
];

export type ChartBar = {
  series: ChartSeries;
  fillClass: string;
  cents: number;
  // 0 to 1 of the shared maximum, so bars of every month and series compare.
  fraction: number;
};

export type ChartColumn = {
  month: string;
  label: string;
  current: boolean;
  bars: ChartBar[];
};

export type LegendItem = {
  series: ChartSeries;
  label: string;
  swatchClass: string;
};

export type Rect = { left: number; top: number; width: number; height: number };
export type Size = { width: number; height: number };

export type TooltipPlacement = {
  left: number;
  top: number;
  maxHeight: number | null;
  maxWidth: number | null;
};

// One scale for all bars, so a month's height reads against every other month.
// A negative value has no room below the baseline on this 0-to-maximum scale,
// so it is drawn as an empty bar; the tooltip still shows the signed value.
export function chartBars(months: MonthSummary[]): ChartColumn[] {
  const maximum = Math.max(
    0,
    ...months.flatMap((month) => SERIES_DEFINITIONS.map((definition) => definition.read(month))),
  );
  return months.map((month) => ({
    month: month.month,
    label: shortLabel(month.month),
    current: month.current,
    bars: SERIES_DEFINITIONS.map((definition) => {
      const cents = definition.read(month);
      const fraction = maximum > 0 ? Math.min(1, Math.max(0, cents / maximum)) : 0;
      return { series: definition.key, fillClass: definition.fillClass, cents, fraction };
    }),
  }));
}

export function legendItems(): LegendItem[] {
  return SERIES_DEFINITIONS.map((definition) => ({
    series: definition.key,
    label: definition.label,
    swatchClass: definition.swatchClass,
  }));
}

// With hideAmounts the name keeps the month and, for the current month, its so-far note,
// so no R$ amount is read out while values are hidden.
export function chartAccessibleName(month: MonthSummary, hideAmounts: boolean): string {
  const when = month.current ? `${formatMonthLong(month.month)} (${SO_FAR_TEXT})` : formatMonthLong(month.month);
  if (hideAmounts) return when;
  const parts = SERIES_DEFINITIONS.map((definition) => `${definition.label.toLowerCase()} ${formatBrl(definition.read(month))}`);
  return `${when}: ${parts.join(", ")}`;
}

// The tooltip is fixed to the viewport, in the same coordinates as the anchor. It
// sits above the anchor when that fits, else below, and never leaves the viewport
// rectangle. A tooltip wider or taller than the usable area is capped to it, and
// the cap scrolls or wraps inside the tooltip.
export function placeTooltip({
  anchor,
  tooltip,
  viewport,
  margin,
}: {
  anchor: Rect;
  tooltip: Size;
  viewport: Rect;
  margin: number;
}): TooltipPlacement {
  const usableWidth = Math.max(0, viewport.width - 2 * margin);
  const usableHeight = Math.max(0, viewport.height - 2 * margin);
  const minTop = viewport.top + margin;
  const bottomLimit = viewport.top + viewport.height - margin;
  const widthCapped = tooltip.width > usableWidth;
  const width = widthCapped ? usableWidth : tooltip.width;
  const maxWidth = widthCapped ? usableWidth : null;
  const minLeft = viewport.left + margin;
  const maxLeft = viewport.left + viewport.width - margin - width;
  const left = Math.max(minLeft, Math.min(anchor.left, maxLeft));

  if (tooltip.height > usableHeight) {
    return { left, top: minTop, maxHeight: usableHeight, maxWidth };
  }

  const aboveTop = anchor.top - margin - tooltip.height;
  if (aboveTop >= minTop) {
    return { left, top: aboveTop, maxHeight: null, maxWidth };
  }

  const belowTop = anchor.top + anchor.height + margin;
  const fitsBelow = belowTop + tooltip.height <= bottomLimit;
  const top = fitsBelow ? belowTop : bottomLimit - tooltip.height;
  return { left, top, maxHeight: null, maxWidth };
}

// Fixed positioning is relative to the layout viewport, so the visual viewport's
// offset is needed to place a tooltip inside what the reader sees while pinch-zoomed.
export function viewportRect(source: {
  innerWidth: number;
  innerHeight: number;
  visualViewport: Rect | null;
}): Rect {
  if (source.visualViewport !== null) return source.visualViewport;
  return { left: 0, top: 0, width: source.innerWidth, height: source.innerHeight };
}
