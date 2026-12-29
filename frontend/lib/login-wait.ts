// Retry-After may be seconds or an HTTP date. Only whole seconds are turned
// into a wait; a date falls back to the generic sentence because the clock
// of the browser and the server may disagree.
export function loginWaitMessage(retryAfter: string | null): string {
  const seconds = parseRetryAfterSeconds(retryAfter);
  if (seconds === null) {
    return "Too many attempts. Try again later.";
  }
  const minutes = Math.ceil(seconds / 60);
  const unit = minutes === 1 ? "minute" : "minutes";
  return `Too many attempts. Try again in ${minutes} ${unit}.`;
}

function parseRetryAfterSeconds(value: string | null): number | null {
  if (value === null) return null;
  if (!/^\d+$/.test(value)) return null;
  const seconds = Number(value);
  return seconds > 0 ? seconds : null;
}
