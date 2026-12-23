import { useCallback, useEffect, useReducer, useRef, type RefObject } from "react";
import { INITIAL_PINNED_STATE, PINNED_EVENT, pinnedReducer } from "./pinned-detail";
import { DISMISS_SOURCE, shouldDismiss } from "./pinned-dismiss";
import { isRestoringFocus } from "./use-focus-return";

const POINTER_DOWN = "pointerdown";
const WINDOW_SCROLL = "scroll";
const KEY_DOWN = "keydown";
const ESCAPE_KEY = "Escape";
const DEFAULT_DISMISS_ON_SCROLL = true;
const HOVER_QUERY = "(hover: hover)";
const TOUCH_POINTER = "touch";
const FOCUS_VISIBLE_QUERY = ":focus-visible";

export type PreviewOrigin = "pointer" | "focus";

export type PinnedDetailOptions = {
  // Page scroll closes the detail by default. Pass false when the detail sits
  // below content the reader must scroll past, and it has its own close control.
  dismissOnScroll?: boolean;
  onEscape?: () => void;
  // True while another detail or panel is open: no hover or focus preview then.
  previewBlocked?: boolean;
};

export type PinnedDetail = {
  pinned: string | null;
  preview: string | null;
  tap: (key: string) => void;
  dismiss: () => void;
  previewOpenPointer: (key: string, element: HTMLElement, pointerType: string) => void;
  previewOpenFocus: (key: string, element: HTMLElement) => void;
  previewClear: (key: string) => void;
  containerRef: RefObject<HTMLElement | null>;
};

// A mouse or pen hover on a device whose primary pointer can hover. A touch
// pointer never previews, even on a laptop whose primary pointer can hover.
export function canPreviewPointer(pointerType: string): boolean {
  if (pointerType === TOUCH_POINTER) return false;
  return typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia(HOVER_QUERY).matches;
}

// Focus previews only for keyboard-style focus. A click focuses a button without
// :focus-visible, and a focus handed back after a panel closes is suppressed.
export function canPreviewFocus(element: HTMLElement): boolean {
  if (isRestoringFocus()) return false;
  return element.matches(FOCUS_VISIBLE_QUERY);
}

// Outside pointer-downs, Escape and page scroll close the detail. A scroll
// inside a nested wrapper never reaches the window, so it keeps the detail open.
// A preview is cleared by a scroll too, except a focus preview whose anchor is
// still focused: that one is repositioned by the box instead of dismissed.
export function usePinnedDetail(options: PinnedDetailOptions = {}): PinnedDetail {
  const [state, dispatch] = useReducer(pinnedReducer, INITIAL_PINNED_STATE);
  const containerRef = useRef<HTMLElement | null>(null);
  const anchorRef = useRef<HTMLElement | null>(null);
  const originRef = useRef<PreviewOrigin>("pointer");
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
  const previewOpenPointer = useCallback((key: string, element: HTMLElement, pointerType: string) => {
    if (!canPreviewPointer(pointerType)) return;
    anchorRef.current = element;
    originRef.current = "pointer";
    dispatch({ type: PINNED_EVENT.PREVIEW_OPEN, key, blocked: optionsRef.current.previewBlocked });
  }, []);
  const previewOpenFocus = useCallback((key: string, element: HTMLElement) => {
    if (!canPreviewFocus(element)) return;
    anchorRef.current = element;
    originRef.current = "focus";
    dispatch({ type: PINNED_EVENT.PREVIEW_OPEN, key, blocked: optionsRef.current.previewBlocked });
  }, []);
  const previewClear = useCallback((key: string) => dispatch({ type: PINNED_EVENT.PREVIEW_CLEAR, key }), []);

  useEffect(() => {
    if (previewBlocked && preview !== null) dispatch({ type: PINNED_EVENT.PREVIEW_CLEAR, key: preview });
  }, [previewBlocked, preview]);

  useEffect(() => {
    if (!isPinned && preview === null) return;

    // A focus preview stays while its anchor holds focus, so the keyboard reader keeps it.
    const keepsFocusPreview = () => originRef.current === "focus" && anchorRef.current !== null && anchorRef.current === document.activeElement;
    const clearPreview = () => {
      if (preview !== null && !keepsFocusPreview()) dispatch({ type: PINNED_EVENT.PREVIEW_CLEAR, key: preview });
    };

    const onPointerDown = (event: PointerEvent) => {
      const container = containerRef.current;
      const insideContainer = container !== null && event.target instanceof Node && container.contains(event.target);
      if (shouldDismiss({ source: DISMISS_SOURCE.POINTER, insideContainer }, optionsRef.current)) dismiss();
    };
    const onScroll = (event: Event) => {
      clearPreview();
      if (!isPinned) return;
      const fromWindow = event.target === document;
      if (shouldDismiss({ source: DISMISS_SOURCE.SCROLL, fromWindow }, optionsRef.current)) dismiss();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== ESCAPE_KEY) return;
      clearPreview();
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

  return { pinned: state.pinned, preview, tap, dismiss, previewOpenPointer, previewOpenFocus, previewClear, containerRef };
}
