import type { CashflowSummary, OverrideCategories } from "./cashflow-types";

// Only the newest summary request may apply. A response from an older request is dropped, whether
// it succeeded or failed, so quick saves cannot leave older totals on screen.
export type RequestGate = {
  // Starts a request and returns its id.
  next: () => number;
  isLatest: (id: number) => boolean;
  // Drops every request still in flight.
  invalidate: () => void;
};

export function createRequestGate(): RequestGate {
  let latest = 0;
  return {
    next: () => {
      latest += 1;
      return latest;
    },
    isLatest: (id) => id === latest,
    invalidate: () => {
      latest += 1;
    },
  };
}

// The server page's props may arrive late (a router refresh or a cached payload). Once the client
// has re-read the summary, those props are older than what is on screen, so they are not applied.
export function shouldAdoptInitial(clientReadApplied: boolean): boolean {
  return !clientReadApplied;
}

// A category refresh replaces only the override category lists. Totals, banners and every other field stay as
// the newest read left them, so an older category response cannot roll them back.
export function withOverrideCategories(summary: CashflowSummary, categories: OverrideCategories): CashflowSummary {
  return { ...summary, override_categories: categories };
}
