export const PINNED_EVENT = {
  TAP: "tap",
  DISMISS: "dismiss",
} as const;

export type PinnedState = { pinned: string | null };

export type PinnedEvent = { type: typeof PINNED_EVENT.TAP; key: string } | { type: typeof PINNED_EVENT.DISMISS };

export const INITIAL_PINNED_STATE: PinnedState = { pinned: null };

// Tapping the pinned key again closes it, so a tap is a toggle for that key
// and a plain switch for any other key.
export function pinnedReducer(state: PinnedState, event: PinnedEvent): PinnedState {
  switch (event.type) {
    case PINNED_EVENT.TAP:
      return state.pinned === event.key ? { pinned: null } : { pinned: event.key };
    case PINNED_EVENT.DISMISS:
      return { pinned: null };
  }
}
