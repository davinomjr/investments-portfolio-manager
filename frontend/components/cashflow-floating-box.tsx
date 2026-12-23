"use client";

import { useLayoutEffect, useRef, type ReactNode, type RefObject } from "react";
import { placeTooltip, TOOLTIP_MARGIN_PX, viewportRect } from "@/lib/cashflow-chart";
import { CARD_SOLID_BG_CLASS } from "@/lib/cashflow-style";

// Scroll is captured so a scrolled ancestor moves the anchor and the box follows it.
const PLACEMENT_EVENTS = ["resize", "orientationchange"] as const;
const SCROLL_EVENT = "scroll";
const SCROLL_OPTIONS: AddEventListenerOptions = { capture: true, passive: true };

// Positions a fixed box beside its anchor, inside the visual viewport. Position and
// caps are written to the element, not held in React state: React would not rewrite
// a cap it considers unchanged, so a stale maxHeight could survive a resize.
export function useFloatingPlacement(boxRef: RefObject<HTMLDivElement | null>, anchor: HTMLElement | null) {
  useLayoutEffect(() => {
    const box = boxRef.current;
    if (box === null || anchor === null) return;

    const place = () => {
      box.style.maxWidth = "";
      box.style.maxHeight = "";
      const naturalWidth = box.offsetWidth;
      const rect = anchor.getBoundingClientRect();
      const anchorRect = { left: rect.left, top: rect.top, width: rect.width, height: rect.height };
      const visual = window.visualViewport;
      const viewport = viewportRect({
        innerWidth: window.innerWidth,
        innerHeight: window.innerHeight,
        visualViewport: visual ? { left: visual.offsetLeft, top: visual.offsetTop, width: visual.width, height: visual.height } : null,
      });
      let result = placeTooltip({
        anchor: anchorRect,
        tooltip: { width: naturalWidth, height: box.offsetHeight },
        viewport,
        margin: TOOLTIP_MARGIN_PX,
      });
      // A width cap changes the wrapping, so the height is measured again under it.
      if (result.maxWidth !== null) {
        box.style.maxWidth = `${result.maxWidth}px`;
        result = placeTooltip({
          anchor: anchorRect,
          tooltip: { width: naturalWidth, height: box.offsetHeight },
          viewport,
          margin: TOOLTIP_MARGIN_PX,
        });
      }
      box.style.left = `${result.left}px`;
      box.style.top = `${result.top}px`;
      box.style.maxWidth = result.maxWidth === null ? "" : `${result.maxWidth}px`;
      box.style.maxHeight = result.maxHeight === null ? "" : `${result.maxHeight}px`;
      box.style.visibility = "visible";
    };

    place();
    for (const event of PLACEMENT_EVENTS) window.addEventListener(event, place);
    document.addEventListener(SCROLL_EVENT, place, SCROLL_OPTIONS);
    return () => {
      for (const event of PLACEMENT_EVENTS) window.removeEventListener(event, place);
      document.removeEventListener(SCROLL_EVENT, place, SCROLL_OPTIONS);
    };
  }, [anchor, boxRef]);
}

// A hover or focus preview: read-only, never takes pointer events, so it cannot
// hold the hover it was opened by. It has no aria-label: the heading inside names
// it, and aria-describedby on the anchor reads the content.
export function PreviewBox({ id, anchor, children }: { id: string; anchor: HTMLElement | null; children: ReactNode }) {
  const boxRef = useRef<HTMLDivElement>(null);
  useFloatingPlacement(boxRef, anchor);
  return (
    <div
      ref={boxRef}
      id={id}
      role="tooltip"
      style={{ position: "fixed", left: 0, top: 0, visibility: "hidden", overflowY: "auto", pointerEvents: "none" }}
      className={`z-30 w-64 rounded-2xl border border-white/15 ${CARD_SOLID_BG_CLASS} p-4 shadow-xl`}
    >
      {children}
    </div>
  );
}
