import { useCallback, useEffect, useReducer, useRef, type RefObject } from "react";
import { INITIAL_PINNED_STATE, PINNED_EVENT, pinnedReducer } from "./pinned-detail";

const POINTER_DOWN = "pointerdown";
const WINDOW_SCROLL = "scroll";
const KEY_DOWN = "keydown";
const ESCAPE_KEY = "Escape";

export type PinnedDetail = {
  pinned: string | null;
  tap: (key: string) => void;
  dismiss: () => void;
  containerRef: RefObject<HTMLElement | null>;
};

// Taps and outside pointer-downs are handled here so the pinned detail behaves
// the same wherever it is used. Only window scroll dismisses; scrolling inside
// a nested wrapper does not reach the window and must keep the detail open.
export function usePinnedDetail(): PinnedDetail {
  const [state, dispatch] = useReducer(pinnedReducer, INITIAL_PINNED_STATE);
  const containerRef = useRef<HTMLElement | null>(null);
  const isPinned = state.pinned !== null;

  const tap = useCallback((key: string) => dispatch({ type: PINNED_EVENT.TAP, key }), []);
  const dismiss = useCallback(() => dispatch({ type: PINNED_EVENT.DISMISS }), []);

  useEffect(() => {
    if (!isPinned) return;

    const onPointerDown = (event: PointerEvent) => {
      const container = containerRef.current;
      if (container !== null && event.target instanceof Node && container.contains(event.target)) return;
      dismiss();
    };
    const onScroll = (event: Event) => {
      if (event.target === document) dismiss();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === ESCAPE_KEY) dismiss();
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
