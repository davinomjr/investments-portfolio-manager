import { describe, expect, it } from "vitest";
import { isScrolledSideways } from "./cashflow-scroll-edge";

describe("isScrolledSideways", () => {
  it.each([
    { name: "at rest", scrollLeft: 0, want: false },
    { name: "a fraction of a pixel", scrollLeft: 0.5, want: true },
    { name: "one pixel", scrollLeft: 1, want: true },
    { name: "scrolled far", scrollLeft: 320, want: true },
    { name: "iOS overscroll on the left", scrollLeft: -24, want: false },
    { name: "negative fraction", scrollLeft: -0.5, want: false },
  ])("$name", ({ scrollLeft, want }) => {
    expect(isScrolledSideways(scrollLeft)).toBe(want);
  });
});
