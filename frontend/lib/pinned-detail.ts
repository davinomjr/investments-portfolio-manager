export const PINNED_EVENT = {
  TAP: "tap",
  DISMISS: "dismiss",
  PREVIEW_OPEN: "preview-open",
  PREVIEW_CLEAR: "preview-clear",
} as const;

// A preview is transient: hover or keyboard focus shows it, and only a leave
// or blur of that same key clears it. A pinned detail always wins over it.
export type PinnedState = { pinned: string | null; preview: string | null };

export type PinnedEvent =
  | { type: typeof PINNED_EVENT.TAP; key: string }
  | { type: typeof PINNED_EVENT.DISMISS }
  | { type: typeof PINNED_EVENT.PREVIEW_OPEN; key: string; blocked: boolean }
  | { type: typeof PINNED_EVENT.PREVIEW_CLEAR; key: string };

export const INITIAL_PINNED_STATE: PinnedState = { pinned: null, preview: null };

// Tapping the pinned key again closes it, so a tap is a toggle for that key
// and a plain switch for any other key. A tap also replaces any preview.
// A preview opens only while nothing is pinned and no side or override panel
// is open (`blocked`), so hover can never stack on top of a pinned detail.
// Clearing a preview never touches the pinned key.
export function pinnedReducer(state: PinnedState, event: PinnedEvent): PinnedState {
  switch (event.type) {
    case PINNED_EVENT.TAP:
      return state.pinned === event.key
        ? { pinned: null, preview: null }
        : { pinned: event.key, preview: null };
    case PINNED_EVENT.DISMISS:
      return { pinned: null, preview: null };
    case PINNED_EVENT.PREVIEW_OPEN:
      if (state.pinned !== null || event.blocked) return state;
      return state.preview === event.key ? state : { ...state, preview: event.key };
    case PINNED_EVENT.PREVIEW_CLEAR:
      return state.preview === event.key ? { ...state, preview: null } : state;
  }
}
