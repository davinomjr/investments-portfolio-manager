import { describe, expect, it } from "vitest";
import { DISMISS_SOURCE, shouldDismiss, type DismissSignal } from "./pinned-dismiss";

const SCROLL_ON = { dismissOnScroll: true };
const SCROLL_OFF = { dismissOnScroll: false };

describe("shouldDismiss", () => {
  it.each([
    ["outside pointer", { source: DISMISS_SOURCE.POINTER, insideContainer: false }, SCROLL_ON, true],
    ["inside pointer", { source: DISMISS_SOURCE.POINTER, insideContainer: true }, SCROLL_ON, false],
    ["escape", { source: DISMISS_SOURCE.ESCAPE, defaultPrevented: false }, SCROLL_ON, true],
    ["escape already handled", { source: DISMISS_SOURCE.ESCAPE, defaultPrevented: true }, SCROLL_ON, false],
    ["window scroll, dismiss on scroll", { source: DISMISS_SOURCE.SCROLL, fromWindow: true }, SCROLL_ON, true],
    ["window scroll, dismiss on scroll off", { source: DISMISS_SOURCE.SCROLL, fromWindow: true }, SCROLL_OFF, false],
    ["element scroll, dismiss on scroll", { source: DISMISS_SOURCE.SCROLL, fromWindow: false }, SCROLL_ON, false],
    ["element scroll, dismiss on scroll off", { source: DISMISS_SOURCE.SCROLL, fromWindow: false }, SCROLL_OFF, false],
  ] satisfies [string, DismissSignal, { dismissOnScroll: boolean }, boolean][])("%s", (_name, signal, options, want) => {
    expect(shouldDismiss(signal, options)).toBe(want);
  });
});
