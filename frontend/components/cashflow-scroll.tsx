"use client";

import { type ReactNode, useEffect, useRef, useState } from "react";
import { isScrolledSideways } from "@/lib/cashflow-scroll-edge";

// Horizontal scroll container for a Cash Flow table. It sets data-edge on itself
// so the table's pinned column can draw its edge. Scroll events cannot cover
// content changes, so the table's size is observed as well.
export function CashflowScroll({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const [scrolled, setScrolled] = useState(false);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;

    const update = () => setScrolled(isScrolledSideways(el.scrollLeft));
    const resize = new ResizeObserver(update);
    const observeTable = () => {
      resize.disconnect();
      resize.observe(el);
      if (el.firstElementChild) resize.observe(el.firstElementChild);
      update();
    };
    const mutations = new MutationObserver(observeTable);

    observeTable();
    mutations.observe(el, { childList: true, subtree: true });
    el.addEventListener("scroll", update, { passive: true });
    return () => {
      el.removeEventListener("scroll", update);
      mutations.disconnect();
      resize.disconnect();
    };
  }, []);

  return (
    <div ref={ref} data-edge={scrolled ? "on" : "off"} className="group/scroll min-w-0 overflow-x-auto">
      {children}
    </div>
  );
}
