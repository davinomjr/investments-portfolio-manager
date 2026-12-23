"use client";

import { X } from "lucide-react";
import { useEffect, useId, useRef, type ReactNode } from "react";
import { focusRestoring } from "@/lib/use-focus-return";
import { HOVER_BUTTON_CLASS } from "@/lib/cashflow-style";
import { useDetailOpenReport } from "@/components/cashflow-preview-gate";

const ESCAPE_KEY = "Escape";
const TAB_KEY = "Tab";
const CLOSE_LABEL = "Close";
const BODY_LABEL = "Panel content";
const FOCUSABLE_SELECTOR =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

// Mounted while open: render it only when there is something to show, and it unmounts on close.
// Focus moves into the dialog on mount and goes back to the element that had focus on unmount.
export function CashflowSidePanel({
  title,
  onClose,
  children,
  footer,
  closeDisabled = false,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  // Set while an action is in flight: the X is disabled and Escape is ignored by the caller.
  closeDisabled?: boolean;
  // Pinned below the scrolling body, so its buttons stay reachable on short screens.
  footer?: ReactNode;
}) {
  const panelRef = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);
  const titleId = useId();
  // Mounted only while open, so being mounted is the whole "panel open" signal.
  const gateId = useId();
  useDetailOpenReport(gateId, true);

  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    const returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    panelRef.current?.focus();

    function onKeyDown(event: KeyboardEvent) {
      const panel = panelRef.current;
      if (event.key === ESCAPE_KEY) {
        event.preventDefault();
        onCloseRef.current();
        return;
      }
      if (event.key !== TAB_KEY || panel === null) return;
      const focusable = Array.from(panel.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR));
      if (focusable.length === 0) return;
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      const active = document.activeElement;
      if (event.shiftKey && (active === first || active === panel)) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && active === last) {
        event.preventDefault();
        first.focus();
      }
    }

    // Focus can leave through a pointer or a script; pull it back to the first control.
    function onFocusIn(event: FocusEvent) {
      const panel = panelRef.current;
      if (panel === null || !(event.target instanceof Node) || panel.contains(event.target)) return;
      const first = panel.querySelector<HTMLElement>(FOCUSABLE_SELECTOR);
      (first ?? panel).focus();
    }

    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("focusin", onFocusIn);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("focusin", onFocusIn);
      document.body.style.overflow = previousOverflow;
      if (returnFocus !== null) focusRestoring(returnFocus);
    };
  }, []);

  return (
    <div className="fixed inset-0 z-50 flex justify-end md:bg-black/50">
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="flex h-[100dvh] max-h-[100dvh] w-full flex-col overflow-hidden bg-[#1e2130] text-white outline-none md:w-[min(42rem,100vw)] md:border-l md:border-white/15"
      >
        <div className="flex shrink-0 items-start justify-between gap-3 border-b border-white/10 p-4 md:p-5">
          <h2 id={titleId} className="min-w-0 break-words text-xl font-semibold leading-tight">
            {title}
          </h2>
          <button
            type="button"
            onClick={onClose}
            disabled={closeDisabled}
            aria-label={CLOSE_LABEL}
            className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-white/20 text-white/80 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${HOVER_BUTTON_CLASS}`}
          >
            <X aria-hidden="true" className="h-4 w-4" />
          </button>
        </div>
        <div tabIndex={0} role="region" aria-label={BODY_LABEL} className="min-h-0 flex-1 overflow-y-auto p-4 md:p-5 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white">
          {children}
        </div>
        {footer ? <div className="shrink-0 border-t border-white/10 bg-[#1e2130] p-4 md:p-5">{footer}</div> : null}
      </div>
    </div>
  );
}
