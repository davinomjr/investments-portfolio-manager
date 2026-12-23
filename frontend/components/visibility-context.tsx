"use client";

import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { setPositionsVisibility } from "@/lib/api";

type VisibilityContextType = {
  visible: boolean;
  toggle: () => void;
};

const VisibilityContext = createContext<VisibilityContextType>({
  visible: true,
  toggle: () => {},
});

const STORAGE_KEY = "portfolio-values-visible";
// Read by the CSS rule that masks <Money> amounts for server-rendered markup.
export const VALUES_HIDDEN_ATTRIBUTE = "data-values-hidden";

export function VisibilityProvider({ children }: { children: ReactNode }) {
  const [visible, setVisible] = useState(true);

  useEffect(() => {
    const stored = localStorage.getItem(STORAGE_KEY);
    if (stored !== null) setVisible(stored === "true");
  }, []);

  useEffect(() => {
    const root = document.documentElement;
    if (visible) root.removeAttribute(VALUES_HIDDEN_ATTRIBUTE);
    else root.setAttribute(VALUES_HIDDEN_ATTRIBUTE, "");
  }, [visible]);

  function toggle() {
    const next = !visible;
    setVisible(next);
    localStorage.setItem(STORAGE_KEY, String(next));
    setPositionsVisibility(next);
  }

  return (
    <VisibilityContext.Provider value={{ visible, toggle }}>
      {children}
    </VisibilityContext.Provider>
  );
}

export function useVisibility() {
  return useContext(VisibilityContext);
}
