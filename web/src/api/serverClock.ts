let serverAheadMs = 0;

/** Every answer tells the time. */
export function learnServerTime(response: Response) {
  const date = Date.parse(response.headers.get("Date") ?? "");
  // The header has whole seconds, so on average it is half a second behind.
  if (!Number.isNaN(date)) serverAheadMs = date + 500 - Date.now();
}

/** The server's clock. A timer must not depend on how the visitor's is set. */
export const serverNow = () => Date.now() + serverAheadMs;
