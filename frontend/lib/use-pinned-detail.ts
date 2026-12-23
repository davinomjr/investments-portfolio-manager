import { useCallback, useEffect, useReducer, useRef, type RefObject } from "react";
import { INITIAL_PINNED_STATE, PINNED_EVENT, pinnedReducer } from "./pinned-detail";
import { DISMISS_SOURCE, shouldDismiss } from "./pinned-dismiss";

const POINTER_DOWN = "pointerdown";
const WINDOW_SCROLL = "scroll";
const KEY_DOWN = "keydown";
const ESCAPE_KEY = "Escape";
const DEFAULT_DISMISS_ON_SCROLL = true;
const HOVER_QUERY = "(hover: hover)";

export type PinnedDetailOptions = {
  // Page scroll closes the detail by default. Pass false when the detail sits
  // below content the reader must scroll past, and it has its own close control.
  dismissOnScroll?: boolean;
  onEscape?: () => void;
  // True while a side or override panel is open: no hover or focus preview then.
  previewBlocked?: boolean;
};

export type PinnedDetail = {
  pinned: string | null;
  preview: string | null;
  tap: (key: string) => void;
  dismiss: () => void;
  // Hover and focus previews run only where a fine pointer can hover, so a
  // touch device never sees one. Focus shows the same preview as hover.
  previewOpen: (key: string) => void;
  previewClear: (key: string) => void;
  containerRef: RefObject<HTMLElement | null>;
};

export function canHover(): boolean {
  return typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia(HOVER_QUERY).matches;
}

// Outside pointer-downs, Escape and page scroll close the detail. A scroll
// inside a nested wrapper never reaches the window, so it keeps the detail open.
// A preview is cleared by any scroll, nested or not, because it is not a
// reader-chosen detail and would drift from its anchor.
export function usePinnedDetail(options: PinnedDetailOptions = {}): PinnedDetail {
  const [state, dispatch] = useReducer(pinnedReducer, INITIAL_PINNED_STATE);
  const containerRef = useRef<HTMLElement | null>(null);
  const latest = {
    dismissOnScroll: options.dismissOnScroll ?? DEFAULT_DISMISS_ON_SCROLL,
    onEscape: options.onEscape,
    previewBlocked: options.previewBlocked ?? false,
  };
  const optionsRef = useRef(latest);
  optionsRef.current = latest;
  const isPinned = state.pinned !== null;
  const preview = state.preview;
  const previewBlocked = latest.previewBlocked;

  const tap = useCallback((key: string) => dispatch({ type: PINNED_EVENT.TAP, key }), []);
  const dismiss = useCallback(() => dispatch({ type: PINNED_EVENT.DISMISS }), []);
  const previewOpen = useCallback((key: string) => {
    if (!canHover()) return;
    dispatch({ type: PINNED_EVENT.PREVIEW_OPEN, key, blocked: optionsRef.current.previewBlocked });
  }, []);
  const previewClear = useCallback((key: string) => dispatch({ type: PINNED_EVENT.PREVIEW_CLEAR, key }), []);

  useEffect(() => {
    if (previewBlocked && preview !== null) dispatch({ type: PINNED_EVENT.PREVIEW_CLEAR, key: preview });
  }, [previewBlocked, preview]);

  useEffect(() => {
    if (!isPinned && preview === null) return;

    const onPointerDown = (event: PointerEvent) => {
      const container = containerRef.current;
      const insideContainer = container !== null && event.target instanceof Node && container.contains(event.target);
      if (shouldDismiss({ source: DISMISS_SOURCE.POINTER, insideContainer }, optionsRef.current)) dismiss();
    };
    const onScroll = (event: Event) => {
      if (preview !== null) dispatch({ type: PINNED_EVENT.PREVIEW_CLEAR, key: preview });
      if (!isPinned) return;
      const fromWindow = event.target === document;
      if (shouldDismiss({ source: DISMISS_SOURCE.SCROLL, fromWindow }, optionsRef.current)) dismiss();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== ESCAPE_KEY) return;
      if (preview !== null) dispatch({ type: PINNED_EVENT.PREVIEW_CLEAR, key: preview });
      if (!isPinned) return;
      if (!shouldDismiss({ source: DISMISS_SOURCE.ESCAPE, defaultPrevented: event.defaultPrevented }, optionsRef.current)) return;
      dismiss();
      optionsRef.current.onEscape?.();
    };

    document.addEventListener(POINTER_DOWN, onPointerDown);
    document.addEventListener(WINDOW_SCROLL, onScroll, { capture: true, passive: true });
    document.addEventListener(KEY_DOWN, onKeyDown);
    return () => {
      document.removeEventListener(POINTER_DOWN, onPointerDown);
      document.removeEventListener(WINDOW_SCROLL, onScroll, { capture: true });
      document.removeEventListener(KEY_DOWN, onKeyDown);
    };
  }, [isPinned, preview, dismiss]);

  return { pinned: state.pinned, preview, tap, dismiss, previewOpen, previewClear, containerRef };
}
