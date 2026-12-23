"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

type Gate = {
  report: (source: string, open: boolean) => void;
  blockedFor: (source: string) => boolean;
};

const NO_GATE: Gate = { report: () => undefined, blockedFor: () => false };
const PreviewGateContext = createContext<Gate>(NO_GATE);

// Pinned details and side panels report whether they are open. A hover or focus
// preview is held back while any other source is open, so a preview never stacks on one.
export function PreviewGateProvider({ children }: { children: ReactNode }) {
  const [openSources, setOpenSources] = useState<ReadonlySet<string>>(() => new Set());

  const report = useCallback((source: string, open: boolean) => {
    setOpenSources((previous) => {
      if (previous.has(source) === open) return previous;
      const next = new Set(previous);
      if (open) next.add(source);
      else next.delete(source);
      return next;
    });
  }, []);

  const blockedFor = useCallback((source: string) => [...openSources].some((item) => item !== source), [openSources]);
  const value = useMemo(() => ({ report, blockedFor }), [report, blockedFor]);
  return <PreviewGateContext.Provider value={value}>{children}</PreviewGateContext.Provider>;
}

export function useDetailOpenReport(source: string, open: boolean): void {
  const { report } = useContext(PreviewGateContext);
  useEffect(() => {
    report(source, open);
    return () => report(source, false);
  }, [report, source, open]);
}

export function usePreviewBlocked(source: string): boolean {
  return useContext(PreviewGateContext).blockedFor(source);
}
