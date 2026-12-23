import { describe, expect, it } from "vitest";
import { chartAccessibleName, chartBars, CHART_SERIES, legendItems, placeTooltip, type Rect, type Size, type TooltipPlacement, viewportRect } from "./cashflow-chart";
import type { MonthSummary } from "./cashflow-types";

const MARGIN = 8;
const TOOLTIP = { width: 260, height: 300 };

// Phone (folded and unfolded, upright and sideways) and desktop viewports; 594x368 is the shortest.
const VIEWPORTS = [
  { width: 382, height: 580 },
  { width: 594, height: 368 },
  { width: 669, height: 825 },
  { width: 951, height: 543 },
  { width: 1280, height: 800 },
];

function month(overrides: Partial<MonthSummary> = {}): MonthSummary {
  return {
    month: "2026-03",
    current: false,
    full: true,
    accounts_covered: 3,
    accounts_in_scope: 3,
    income_cents: 1_000_000,
    salary_cents: 1_000_000,
    rsu_cents: 0,
    other_income_cents: 0,
    spending_cents: 500_000,
    surplus_cents: 500_000,
    invested_net_cents: 200_000,
    into_liquidity_net_cents: 0,
    left_in_accounts_cents: 300_000,
    investment_income_cents: 0,
    savings_rate: 0.5,
    ...overrides,
  };
}

function barOf(months: ReturnType<typeof chartBars>, monthKey: string, series: string) {
  const column = months.find((candidate) => candidate.month === monthKey);
  const bar = column?.bars.find((candidate) => candidate.series === series);
  if (bar === undefined) throw new Error(`no ${series} bar for ${monthKey}`);
  return bar;
}

// A viewport whose top-left corner is the layout viewport's origin.
function origin(size: Size): Rect {
  return { left: 0, top: 0, ...size };
}

describe("chartBars", () => {
  it("returns one column per month, oldest first, with three bars each", () => {
    const columns = chartBars([month({ month: "2026-01" }), month({ month: "2026-02", current: true })]);
    expect(columns.map((column) => column.month)).toEqual(["2026-01", "2026-02"]);
    expect(columns[0].bars.map((bar) => bar.series)).toEqual([CHART_SERIES.INCOME, CHART_SERIES.SPENDING, CHART_SERIES.INVESTED]);
    expect(columns[0].label).toBe("Jan 26");
    expect(columns[0].current).toBe(false);
    expect(columns[1].current).toBe(true);
  });

  it("scales every series against one shared maximum across all months", () => {
    const columns = chartBars([
      month({ month: "2026-01", income_cents: 1_000_000, spending_cents: 250_000, invested_net_cents: 500_000 }),
      month({ month: "2026-02", income_cents: 500_000, spending_cents: 500_000, invested_net_cents: 125_000 }),
    ]);
    expect(columns).toHaveLength(2);
    expect(barOf(columns, "2026-01", CHART_SERIES.INCOME).fraction).toBe(1);
    expect(barOf(columns, "2026-01", CHART_SERIES.SPENDING).fraction).toBe(0.25);
    expect(barOf(columns, "2026-01", CHART_SERIES.INVESTED).fraction).toBe(0.5);
    expect(barOf(columns, "2026-02", CHART_SERIES.INCOME).fraction).toBe(0.5);
    expect(barOf(columns, "2026-02", CHART_SERIES.INVESTED).fraction).toBe(0.125);
  });

  it("draws a negative value as an empty bar, because the scale has no room below the baseline", () => {
    const columns = chartBars([month({ invested_net_cents: -300_000, income_cents: 600_000 })]);
    expect(barOf(columns, "2026-03", CHART_SERIES.INVESTED).fraction).toBe(0);
    expect(barOf(columns, "2026-03", CHART_SERIES.INCOME).fraction).toBe(1);
  });

  it("keeps every fraction at zero when all values are zero or negative", () => {
    const columns = chartBars([month({ income_cents: 0, spending_cents: -100, invested_net_cents: -5 })]);
    for (const bar of columns[0].bars) expect(bar.fraction).toBe(0);
  });

  it("returns no columns for no months", () => {
    expect(chartBars([])).toEqual([]);
  });
});

describe("legendItems", () => {
  it("lists Income, Spending and Invested in order, each with a colour class that is not green or red", () => {
    const items = legendItems();
    expect(items.map((item) => item.label)).toEqual(["Income", "Spending", "Invested"]);
    for (const item of items) {
      expect(item.swatchClass).toMatch(/^bg-(sky|amber|violet)-300/);
    }
  });
});

describe("chartAccessibleName", () => {
  const november = month({ month: "2026-11", income_cents: 123_400, spending_cents: 50_000, invested_net_cents: -20_000 });

  it("names the month with its three values when amounts are shown", () => {
    expect(chartAccessibleName(november, false)).toBe("November 2026: income R$ 1.234, spending R$ 500, invested -R$ 200");
  });

  it("marks the current month as so far when amounts are shown", () => {
    expect(chartAccessibleName(month({ month: "2026-12", current: true }), false)).toMatch(/^December 2026 \(so far\):/);
  });

  it("drops every amount when hidden, leaving the month name only", () => {
    expect(chartAccessibleName(november, true)).toBe("November 2026");
    expect(chartAccessibleName(november, true)).not.toMatch(/R\$|-/);
  });

  it("keeps so far for the current month when hidden", () => {
    expect(chartAccessibleName(month({ month: "2026-12", current: true }), true)).toBe("December 2026 (so far)");
  });
});

describe("placeTooltip", () => {
  function fits(result: TooltipPlacement, viewport: Rect, tooltip: Size) {
    const height = result.maxHeight ?? tooltip.height;
    const width = result.maxWidth ?? tooltip.width;
    expect(result.left).toBeGreaterThanOrEqual(viewport.left + MARGIN);
    expect(result.left + width).toBeLessThanOrEqual(viewport.left + viewport.width - MARGIN);
    expect(result.top).toBeGreaterThanOrEqual(viewport.top + MARGIN);
    expect(result.top + height).toBeLessThanOrEqual(viewport.top + viewport.height - MARGIN);
  }

  const anchorAt = (left: number, top: number) => ({ left, top, width: 44, height: 160 });

  it.each(VIEWPORTS)("keeps a 260x300 tooltip inside $width x $height for anchors on each edge", (size) => {
    const viewport = origin(size);
    const anchors = [
      anchorAt(0, size.height / 2),
      anchorAt(size.width - 44, size.height / 2),
      anchorAt(size.width / 2, 0),
      anchorAt(size.width / 2, size.height - 160),
    ];
    for (const anchor of anchors) {
      const result = placeTooltip({ anchor, tooltip: TOOLTIP, viewport, margin: MARGIN });
      fits(result, viewport, TOOLTIP);
    }
  });

  it("places above the anchor when there is room, with no max height", () => {
    const viewport = origin({ width: 951, height: 543 });
    const result = placeTooltip({ anchor: anchorAt(400, 400), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(result).toEqual({ left: 400, top: 400 - MARGIN - TOOLTIP.height, maxHeight: null, maxWidth: null });
  });

  it("places below the anchor when there is no room above", () => {
    const viewport = origin({ width: 951, height: 543 });
    const result = placeTooltip({ anchor: anchorAt(400, 20), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(result.top).toBe(20 + 160 + MARGIN);
    fits(result, viewport, TOOLTIP);
  });

  it("clamps left to the left margin for an anchor on the left edge", () => {
    const viewport = origin({ width: 382, height: 580 });
    const result = placeTooltip({ anchor: anchorAt(-30, 300), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(result.left).toBe(MARGIN);
  });

  it("clamps left so the tooltip ends at the right margin for an anchor on the right edge", () => {
    const viewport = origin({ width: 382, height: 580 });
    const result = placeTooltip({ anchor: anchorAt(370, 300), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(result.left).toBe(viewport.width - MARGIN - TOOLTIP.width);
  });

  it("at 594x368 a tooltip taller than the free space scrolls inside the viewport", () => {
    const viewport = origin({ width: 594, height: 368 });
    const tall = { width: 260, height: 400 };
    const result = placeTooltip({ anchor: anchorAt(200, 150), tooltip: tall, viewport, margin: MARGIN });
    expect(result.maxHeight).toBe(viewport.height - 2 * MARGIN);
    expect(result.top).toBe(MARGIN);
    fits(result, viewport, tall);
  });

  it("at 594x368 a tooltip that fits is not constrained, and stays inside", () => {
    const viewport = origin({ width: 594, height: 368 });
    const result = placeTooltip({ anchor: anchorAt(200, 150), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(result.maxHeight).toBeNull();
    fits(result, viewport, TOOLTIP);
  });

  it("at 382x580 a 260x300 tooltip for an anchor near the bottom stays above the anchor", () => {
    const viewport = origin({ width: 382, height: 580 });
    const result = placeTooltip({ anchor: anchorAt(100, 500), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(result.top + TOOLTIP.height).toBeLessThanOrEqual(500);
    fits(result, viewport, TOOLTIP);
  });

  it("caps the width at the viewport margins when the tooltip is wider than the viewport, and pins left to the margin", () => {
    const viewport = origin({ width: 240, height: 500 });
    const result = placeTooltip({ anchor: anchorAt(120, 200), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(result.maxWidth).toBe(viewport.width - 2 * MARGIN);
    expect(result.left).toBe(MARGIN);
    fits(result, viewport, TOOLTIP);
  });

  it("leaves the width uncapped when the tooltip fits horizontally", () => {
    const result = placeTooltip({ anchor: anchorAt(120, 200), tooltip: TOOLTIP, viewport: origin({ width: 382, height: 580 }), margin: MARGIN });
    expect(result.maxWidth).toBeNull();
  });

  it("re-placing with the height measured under the width cap keeps the tooltip inside", () => {
    const viewport = origin({ width: 240, height: 400 });
    const first = placeTooltip({ anchor: anchorAt(120, 200), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(first.maxWidth).toBe(224);
    // Under the 224px cap the text wraps, so the box is taller than it was uncapped.
    const second = placeTooltip({ anchor: anchorAt(120, 200), tooltip: { width: 260, height: 420 }, viewport, margin: MARGIN });
    expect(second.maxHeight).toBe(384);
    expect(second.top).toBe(MARGIN);
    fits(second, viewport, { width: 260, height: 420 });
  });

  it("keeps the tooltip inside a visual viewport that is scrolled away from the layout origin", () => {
    // Pinch-zoomed: the visible area starts at (120, 90) in layout coordinates.
    const viewport: Rect = { left: 120, top: 90, width: 240, height: 400 };
    const leftEdge = placeTooltip({ anchor: anchorAt(0, 200), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(leftEdge.left).toBe(120 + MARGIN);
    const rightEdge = placeTooltip({ anchor: anchorAt(900, 200), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(rightEdge.left + (rightEdge.maxWidth ?? TOOLTIP.width)).toBeLessThanOrEqual(120 + 240 - MARGIN);
    const bottomEdge = placeTooltip({ anchor: anchorAt(200, 400), tooltip: TOOLTIP, viewport, margin: MARGIN });
    expect(bottomEdge.top + (bottomEdge.maxHeight ?? TOOLTIP.height)).toBeLessThanOrEqual(90 + 400 - MARGIN);
    const tall = placeTooltip({ anchor: anchorAt(200, 200), tooltip: { width: 260, height: 500 }, viewport, margin: MARGIN });
    expect(tall.top).toBe(90 + MARGIN);
    expect(tall.maxHeight).toBe(400 - 2 * MARGIN);
  });

  it("uses the visual viewport rectangle, including its offsets, when the browser reports one", () => {
    expect(
      viewportRect({ innerWidth: 980, innerHeight: 1200, visualViewport: { left: 120, top: 90, width: 382, height: 580 } }),
    ).toEqual({ left: 120, top: 90, width: 382, height: 580 });
  });

  it("falls back to the window inner size at the origin without a visual viewport", () => {
    expect(viewportRect({ innerWidth: 382, innerHeight: 580, visualViewport: null })).toEqual({ left: 0, top: 0, width: 382, height: 580 });
  });

  it("clears the max height when a resize makes the tooltip fit again", () => {
    const tall = { width: 260, height: 400 };
    const small = placeTooltip({ anchor: anchorAt(200, 150), tooltip: tall, viewport: origin({ width: 594, height: 368 }), margin: MARGIN });
    expect(small.maxHeight).toBe(368 - 2 * MARGIN);
    const large = placeTooltip({ anchor: anchorAt(200, 150), tooltip: tall, viewport: origin({ width: 594, height: 800 }), margin: MARGIN });
    expect(large.maxHeight).toBeNull();
    fits(large, origin({ width: 594, height: 800 }), tall);
  });

  it("stays inside for random anchors, tooltip sizes and viewports", () => {
    let seed = 20261222;
    const next = () => {
      seed = (seed * 1103515245 + 12345) % 2147483648;
      return seed / 2147483648;
    };
    for (let index = 0; index < 2000; index += 1) {
      const left = Math.floor(next() * 300) - 150;
      const top = Math.floor(next() * 300) - 150;
      const viewport = { left, top, width: 200 + Math.floor(next() * 1100), height: 200 + Math.floor(next() * 900) };
      const tooltip = { width: 120 + Math.floor(next() * 300), height: 80 + Math.floor(next() * 700) };
      const anchor = {
        left: left + Math.floor(next() * viewport.width),
        top: top + Math.floor(next() * viewport.height),
        width: 44,
        height: 40 + Math.floor(next() * 120),
      };
      const result = placeTooltip({ anchor, tooltip, viewport, margin: MARGIN });
      fits(result, viewport, { width: result.maxWidth ?? tooltip.width, height: result.maxHeight ?? tooltip.height });
    }
  });
});
