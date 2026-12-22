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

export function chartAccessibleName(month: MonthSummary): string {
  const when = month.current ? `${formatMonthLong(month.month)} (${SO_FAR_TEXT})` : formatMonthLong(month.month);
  const parts = SERIES_DEFINITIONS.map((definition) => `${definition.label.toLowerCase()} ${formatBrl(definition.read(month))}`);
  return `${when}: ${parts.join(", ")}`;
}

// The tooltip is fixed to the viewport. It sits above the anchor when that fits,
// else below, and never leaves the viewport. A tooltip wider or taller than the
// usable area is capped to it, and the cap scrolls or wraps inside the tooltip.
export function placeTooltip({
  anchor,
  tooltip,
  viewport,
  margin,
}: {
  anchor: Rect;
  tooltip: Size;
  viewport: Size;
  margin: number;
}): TooltipPlacement {
  const usableWidth = Math.max(0, viewport.width - 2 * margin);
  const usableHeight = Math.max(0, viewport.height - 2 * margin);
  const widthCapped = tooltip.width > usableWidth;
  const width = widthCapped ? usableWidth : tooltip.width;
  const maxWidth = widthCapped ? usableWidth : null;
  const left = Math.max(margin, Math.min(anchor.left, viewport.width - margin - width));

  if (tooltip.height > usableHeight) {
    return { left, top: margin, maxHeight: usableHeight, maxWidth };
  }

  const aboveTop = anchor.top - margin - tooltip.height;
  if (aboveTop >= margin) {
    return { left, top: aboveTop, maxHeight: null, maxWidth };
  }

  const belowTop = anchor.top + anchor.height + margin;
  const fitsBelow = belowTop + tooltip.height <= viewport.height - margin;
  const top = fitsBelow ? belowTop : viewport.height - margin - tooltip.height;
  return { left, top, maxHeight: null, maxWidth };
}

// The visual viewport is what the reader sees; the window inner size can be a
// larger layout viewport, and a tooltip placed against it can land off screen.
export function viewportSize(source: { innerWidth: number; innerHeight: number; visualViewport: Size | null }): Size {
  if (source.visualViewport !== null) return source.visualViewport;
  return { width: source.innerWidth, height: source.innerHeight };
}
