"use client";

import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import { useRouter } from "next/navigation";
import type { OverrideCategories } from "@/lib/cashflow-types";

type OverrideContextValue = {
  categories: OverrideCategories;
  // Bumped after each saved override; lists and the To Review queue reload when it changes.
  refreshVersion: number;
  // Called after a successful save: refreshes the page data and the open lists.
  saved: () => void;
};

const EMPTY_CATEGORIES: OverrideCategories = { spending: [], income: [] };

const OverrideContext = createContext<OverrideContextValue>({
  categories: EMPTY_CATEGORIES,
  refreshVersion: 0,
  saved: () => {},
});

// Mounted in the server page so the categories come from the summary without client fetches.
export function CashflowOverrideProvider({ categories, children }: { categories: OverrideCategories; children: ReactNode }) {
  const router = useRouter();
  const [refreshVersion, setVersion] = useState(0);

  const saved = useCallback(() => {
    setVersion((value) => value + 1);
    router.refresh();
  }, [router]);

  const value = useMemo(() => ({ categories, refreshVersion, saved }), [categories, refreshVersion, saved]);
  return <OverrideContext.Provider value={value}>{children}</OverrideContext.Provider>;
}

export function useCashflowOverrides(): OverrideContextValue {
  return useContext(OverrideContext);
}
