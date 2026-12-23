export const DISMISS_SOURCE = {
  POINTER: "pointer",
  SCROLL: "scroll",
  ESCAPE: "escape",
} as const;

export type DismissSignal =
  | { source: typeof DISMISS_SOURCE.POINTER; insideContainer: boolean }
  | { source: typeof DISMISS_SOURCE.SCROLL; fromWindow: boolean }
  | { source: typeof DISMISS_SOURCE.ESCAPE; defaultPrevented: boolean };

export type DismissOptions = { dismissOnScroll: boolean };

// Scrolling inside an element never dismisses: only the page scrolling counts,
// and only when the caller asked for it. Escape is ignored once another
// listener has handled the key, so an overlay can take it first.
export function shouldDismiss(signal: DismissSignal, options: DismissOptions): boolean {
  switch (signal.source) {
    case DISMISS_SOURCE.POINTER:
      return !signal.insideContainer;
    case DISMISS_SOURCE.SCROLL:
      return options.dismissOnScroll && signal.fromWindow;
    case DISMISS_SOURCE.ESCAPE:
      return !signal.defaultPrevented;
  }
}
