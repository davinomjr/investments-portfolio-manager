// Headers the /api proxy must not forward. Host names the site, not the backend. Transfer-Encoding is per-connection:
// the proxy's fetch frames the body again. Expect was already answered by the site's own server, and fetch rejects it.
const DROPPED_REQUEST_HEADERS = ["host", "transfer-encoding", "expect"];

/** Returns a copy of the incoming request headers that is safe to forward to the backend. */
export function proxyRequestHeaders(incoming: Headers): Headers {
  const headers = new Headers(incoming);
  for (const name of DROPPED_REQUEST_HEADERS) {
    headers.delete(name);
  }
  return headers;
}
