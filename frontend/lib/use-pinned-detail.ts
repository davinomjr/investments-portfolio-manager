import { useCallback, useEffect, useReducer, useRef, type RefObject } from "react";
import { INITIAL_PINNED_STATE, PINNED_EVENT, pinnedReducer } from "./pinned-detail";
import { DISMISS_SOURCE, shouldDismiss } from "./pinned-dismiss";

const POINTER_DOWN = "pointerdown";
const WINDOW_SCROLL = "scroll";
const KEY_DOWN = "keydown";
const ESCAPE_KEY = "Escape";
const DEFAULT_DISMISS_ON_SCROLL = true;

export type PinnedDetailOptions = {
  // Page scroll closes the detail by default. Pass false when the detail sits
  // below content the reader must scroll past, and it has its own close control.
  dismissOnScroll?: boolean;
  onEscape?: () => void;
};

export type PinnedDetail = {
  pinned: string | null;
  tap: (key: string) => void;
  dismiss: () => void;
  containerRef: RefObject<HTMLElement | null>;
};

// Outside pointer-downs, Escape and page scroll close the detail. A scroll
// inside a nested wrapper never reaches the window, so it keeps the detail open.
export function usePinnedDetail(options: PinnedDetailOptions = {}): PinnedDetail {
  const [state, dispatch] = useReducer(pinnedReducer, INITIAL_PINNED_STATE);
  const containerRef = useRef<HTMLElement | null>(null);
  const latest = { dismissOnScroll: options.dismissOnScroll ?? DEFAULT_DISMISS_ON_SCROLL, onEscape: options.onEscape };
  const optionsRef = useRef(latest);
  optionsRef.current = latest;
  const isPinned = state.pinned !== null;

  const tap = useCallback((key: string) => dispatch({ type: PINNED_EVENT.TAP, key }), []);
  const dismiss = useCallback(() => dispatch({ type: PINNED_EVENT.DISMISS }), []);

  useEffect(() => {
    if (!isPinned) return;

    const onPointerDown = (event: PointerEvent) => {
      const container = containerRef.current;
      const insideContainer = container !== null && event.target instanceof Node && container.contains(event.target);
      if (shouldDismiss({ source: DISMISS_SOURCE.POINTER, insideContainer }, optionsRef.current)) dismiss();
    };
    const onScroll = (event: Event) => {
      const fromWindow = event.target === document;
      if (shouldDismiss({ source: DISMISS_SOURCE.SCROLL, fromWindow }, optionsRef.current)) dismiss();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== ESCAPE_KEY) return;
      if (!shouldDismiss({ source: DISMISS_SOURCE.ESCAPE, defaultPrevented: event.defaultPrevented }, optionsRef.current)) return;
      dismiss();
      optionsRef.current.onEscape?.();
    };

    document.addEventListener(POINTER_DOWN, onPointerDown);
    window.addEventListener(WINDOW_SCROLL, onScroll, { passive: true });
    document.addEventListener(KEY_DOWN, onKeyDown);
    return () => {
      document.removeEventListener(POINTER_DOWN, onPointerDown);
      window.removeEventListener(WINDOW_SCROLL, onScroll);
      document.removeEventListener(KEY_DOWN, onKeyDown);
    };
  }, [isPinned, dismiss]);

  return { pinned: state.pinned, tap, dismiss, containerRef };
}
