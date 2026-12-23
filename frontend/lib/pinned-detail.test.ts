import { describe, expect, it } from "vitest";
import { INITIAL_PINNED_STATE, PINNED_EVENT, pinnedReducer, type PinnedState } from "./pinned-detail";

const CLOSED: PinnedState = { pinned: null, preview: null };
const OPEN: PinnedState = { pinned: "2026-03", preview: null };
const PREVIEWING: PinnedState = { pinned: null, preview: "2026-04" };

describe("pinnedReducer", () => {
  it("opens the tapped key when nothing is pinned", () => {
    expect(pinnedReducer(CLOSED, { type: PINNED_EVENT.TAP, key: "2026-03" })).toEqual({ pinned: "2026-03", preview: null });
  });

  it("switches to another key when a different key is tapped", () => {
    expect(pinnedReducer(OPEN, { type: PINNED_EVENT.TAP, key: "2026-04" })).toEqual({ pinned: "2026-04", preview: null });
  });

  it("closes when the pinned key is tapped again", () => {
    expect(pinnedReducer(OPEN, { type: PINNED_EVENT.TAP, key: "2026-03" })).toEqual(CLOSED);
  });

  it("closes on dismiss", () => {
    expect(pinnedReducer(OPEN, { type: PINNED_EVENT.DISMISS })).toEqual(CLOSED);
  });

  it("stays closed on dismiss when nothing is pinned", () => {
    expect(pinnedReducer(CLOSED, { type: PINNED_EVENT.DISMISS })).toEqual(CLOSED);
  });

  it("starts with no pin and no preview", () => {
    expect(INITIAL_PINNED_STATE).toEqual(CLOSED);
  });
});

describe("pinnedReducer hover preview", () => {
  it("opens a preview for a key when nothing is pinned", () => {
    expect(pinnedReducer(CLOSED, { type: PINNED_EVENT.PREVIEW_OPEN, key: "2026-04", blocked: false })).toEqual(PREVIEWING);
  });

  it("ignores a hover while a detail is pinned", () => {
    expect(pinnedReducer(OPEN, { type: PINNED_EVENT.PREVIEW_OPEN, key: "2026-04", blocked: false })).toBe(OPEN);
  });

  it("ignores a hover while a side or override panel is open", () => {
    expect(pinnedReducer(CLOSED, { type: PINNED_EVENT.PREVIEW_OPEN, key: "2026-04", blocked: true })).toBe(CLOSED);
  });

  it("replaces a preview with a tap and clears it", () => {
    expect(pinnedReducer(PREVIEWING, { type: PINNED_EVENT.TAP, key: "2026-05" })).toEqual({ pinned: "2026-05", preview: null });
  });

  it("clears the preview on leave of the same key only", () => {
    expect(pinnedReducer(PREVIEWING, { type: PINNED_EVENT.PREVIEW_CLEAR, key: "2026-04" })).toEqual(CLOSED);
    expect(pinnedReducer(PREVIEWING, { type: PINNED_EVENT.PREVIEW_CLEAR, key: "2026-01" })).toBe(PREVIEWING);
  });

  it("leave never clears a pinned detail", () => {
    const pinnedWithPreview: PinnedState = { pinned: "2026-03", preview: "2026-03" };
    expect(pinnedReducer(pinnedWithPreview, { type: PINNED_EVENT.PREVIEW_CLEAR, key: "2026-03" })).toEqual(OPEN);
  });

  it("dismiss clears both a pinned detail and a preview", () => {
    expect(pinnedReducer(PREVIEWING, { type: PINNED_EVENT.DISMISS })).toEqual(CLOSED);
  });
});
