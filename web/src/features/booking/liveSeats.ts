import { seatStreamUrl } from "../../api/shop";
import type { SeatStates } from "../../api/types";

// Chosen at random between the two, so that pages which lost the same server
// don't all come back in the same moment.
const RECONNECT_MIN_MS = 500;
const RECONNECT_MAX_MS = 2500;
// Each failure in a row doubles the wait, up to 16 times. An EventSource doesn't
// tell us about a 429, so a busy server can't say how long to wait.
const MOST_DOUBLINGS = 4;

/**
 * Reports the seats of an event as they change: first all of them, then only
 * those that differ. After a lost connection it starts again with all of them.
 * Returns a function that ends it.
 */
export function watchSeats(eventId: string, onChange: (seats: SeatStates) => void): () => void {
  let source: EventSource | undefined;
  let timer: number | undefined;
  let failures = 0;

  const stop = () => {
    clearTimeout(timer);
    source?.close();
    source = undefined;
  };
  const start = () => {
    stop();
    source = new EventSource(seatStreamUrl(eventId));
    const receive = (e: MessageEvent<string>) => {
      failures = 0;
      onChange(JSON.parse(e.data).seats);
    };
    source.addEventListener("snapshot", receive);
    source.addEventListener("delta", receive);
    // Browsers reconnect after some errors and give up after others, such as a
    // 502 from nginx. Doing it here treats them all the same.
    source.onerror = () => {
      stop();
      const wait = RECONNECT_MIN_MS + Math.random() * (RECONNECT_MAX_MS - RECONNECT_MIN_MS);
      timer = window.setTimeout(start, wait * 2 ** Math.min(failures++, MOST_DOUBLINGS));
    };
  };
  // A page in the background has no use for this. Without HTTPS a browser also
  // opens only 6 connections per site, so 6 tabs would block the site.
  const onVisibility = () => (document.hidden ? stop() : start());

  document.addEventListener("visibilitychange", onVisibility);
  if (!document.hidden) start();
  return () => {
    document.removeEventListener("visibilitychange", onVisibility);
    stop();
  };
}
