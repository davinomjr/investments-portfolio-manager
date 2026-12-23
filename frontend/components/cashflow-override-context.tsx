"use client";

import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import type { OverrideCategories } from "@/lib/cashflow-types";

type OverrideContextValue = {
  categories: OverrideCategories;
  // Bumped after each saved override; lists and the To Review queue reload when it changes.
  refreshVersion: number;
  // Called after a successful save: re-reads the summary and reloads the open lists.
  saved: () => void;
};

const EMPTY_CATEGORIES: OverrideCategories = { spending: [], income: [] };

const OverrideContext = createContext<OverrideContextValue>({
  categories: EMPTY_CATEGORIES,
  refreshVersion: 0,
  saved: () => {},
});

// Holds no server data itself: the summary lives in CashflowLive, which passes onSaved to re-read it.
export function CashflowOverrideProvider({
  categories,
  onSaved,
  children,
}: {
  categories: OverrideCategories;
  onSaved: () => void;
  children: ReactNode;
}) {
  const [refreshVersion, setVersion] = useState(0);

  const saved = useCallback(() => {
    setVersion((value) => value + 1);
    onSaved();
  }, [onSaved]);

  const value = useMemo(() => ({ categories, refreshVersion, saved }), [categories, refreshVersion, saved]);
  return <OverrideContext.Provider value={value}>{children}</OverrideContext.Provider>;
}

export function useCashflowOverrides(): OverrideContextValue {
  return useContext(OverrideContext);
}
