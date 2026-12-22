import { describe, expect, it } from "vitest";
import { PINNED_EVENT, pinnedReducer, type PinnedState } from "./pinned-detail";

const CLOSED: PinnedState = { pinned: null };

describe("pinnedReducer", () => {
  it("opens the tapped key when nothing is pinned", () => {
    expect(pinnedReducer(CLOSED, { type: PINNED_EVENT.TAP, key: "2026-03" })).toEqual({ pinned: "2026-03" });
  });

  it("switches to another key when a different key is tapped", () => {
    const open: PinnedState = { pinned: "2026-03" };
    expect(pinnedReducer(open, { type: PINNED_EVENT.TAP, key: "2026-04" })).toEqual({ pinned: "2026-04" });
  });

  it("closes when the pinned key is tapped again", () => {
    const open: PinnedState = { pinned: "2026-03" };
    expect(pinnedReducer(open, { type: PINNED_EVENT.TAP, key: "2026-03" })).toEqual({ pinned: null });
  });

  it("closes on dismiss", () => {
    const open: PinnedState = { pinned: "2026-03" };
    expect(pinnedReducer(open, { type: PINNED_EVENT.DISMISS })).toEqual({ pinned: null });
  });

  it("stays closed on dismiss when nothing is pinned", () => {
    expect(pinnedReducer(CLOSED, { type: PINNED_EVENT.DISMISS })).toEqual({ pinned: null });
  });
});
