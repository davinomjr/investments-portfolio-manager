import { describe, expect, it } from "vitest";
import { proxyRequestHeaders } from "./proxy-headers";

const CASES: Array<{
  name: string;
  incoming: Record<string, string>;
  dropped: string[];
  kept: Record<string, string>;
}> = [
  {
    name: "drops host",
    incoming: { host: "example.test", "content-type": "application/json" },
    dropped: ["host"],
    kept: { "content-type": "application/json" },
  },
  {
    name: "drops transfer-encoding for a chunked body",
    incoming: { "transfer-encoding": "chunked", "content-type": "application/json" },
    dropped: ["transfer-encoding"],
    kept: { "content-type": "application/json" },
  },
  {
    name: "drops expect in any letter case",
    incoming: { Expect: "100-continue", "content-type": "application/json" },
    dropped: ["expect"],
    kept: { "content-type": "application/json" },
  },
  {
    name: "keeps the key, the session cookie and the length",
    incoming: {
      authorization: "Bearer fake-key",
      cookie: "auth_token=fake-token",
      "content-length": "12",
      "x-request-id": "fake-id",
    },
    dropped: [],
    kept: {
      authorization: "Bearer fake-key",
      cookie: "auth_token=fake-token",
      "content-length": "12",
      "x-request-id": "fake-id",
    },
  },
];

describe("proxyRequestHeaders", () => {
  for (const tc of CASES) {
    it(tc.name, () => {
      const out = proxyRequestHeaders(new Headers(tc.incoming));
      for (const name of tc.dropped) {
        expect(out.has(name), name).toBe(false);
      }
      for (const [name, value] of Object.entries(tc.kept)) {
        expect(out.get(name), name).toBe(value);
      }
    });
  }

  it("leaves the incoming headers unchanged", () => {
    const incoming = new Headers({ host: "example.test", expect: "100-continue" });
    proxyRequestHeaders(incoming);
    expect(incoming.get("host")).toBe("example.test");
    expect(incoming.get("expect")).toBe("100-continue");
  });
});
