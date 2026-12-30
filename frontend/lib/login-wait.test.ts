import { describe, expect, it } from "vitest";
import { loginWaitMessage } from "./login-wait";

describe("loginWaitMessage", () => {
  it.each([
    ["one second", "1", "Too many attempts. Try again in 1 minute."],
    ["sixty seconds", "60", "Too many attempts. Try again in 1 minute."],
    ["sixty-one seconds rounds up", "61", "Too many attempts. Try again in 2 minutes."],
    ["fifteen minutes", "900", "Too many attempts. Try again in 15 minutes."],
    ["missing", null, "Too many attempts. Try again later."],
    ["empty", "", "Too many attempts. Try again later."],
    ["zero", "0", "Too many attempts. Try again later."],
    ["negative", "-30", "Too many attempts. Try again later."],
    ["decimal", "1.5", "Too many attempts. Try again later."],
    ["non-numeric text", "soon", "Too many attempts. Try again later."],
    ["http date", "Wed, 21 Oct 2026 07:28:00 GMT", "Too many attempts. Try again later."],
  ])("%s", (_name, header, want) => {
    expect(loginWaitMessage(header)).toBe(want);
  });
});
