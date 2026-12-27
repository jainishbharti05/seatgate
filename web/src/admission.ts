import { api, ApiError, isUnanswered, serverNow, type QueueStatus } from "./api";

/** What someone in the waiting room sees. */
export type Place = {
  position?: number; // missing until the server has given one
  estimatedWaitSeconds?: number;
  /** The server didn't answer the last time. The place is kept there. */
  reconnecting: boolean;
};

const RECONNECT_MS = 3000;

const storageKey = (eventId: string) => `seatgate-admission-${eventId}`;

export const forgetAdmission = (eventId: string) => localStorage.removeItem(storageKey(eventId));

/** An admission that this browser got before and that is still good. */
function savedAdmission(eventId: string): string | undefined {
  try {
    const { token, expires } = JSON.parse(localStorage.getItem(storageKey(eventId)) ?? "");
    return Date.parse(expires) > serverNow() ? token : undefined;
  } catch {
    return undefined;
  }
}

function pause(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    const stop = () => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", stop);
      resolve();
    }, ms);
    signal.addEventListener("abort", stop, { once: true });
  });
}

/**
 * Goes through the waiting room and returns the admission token. That is
 * immediate if there is room. It rejects if the server refuses or on abort.
 */
export async function getAdmission(eventId: string, onWait: (place: Place) => void, signal: AbortSignal): Promise<string> {
  const saved = savedAdmission(eventId);
  if (saved) return saved;

  let place: Place = { reconnecting: false };
  let ticket: string | undefined; // set while we have a place
  for (;;) {
    let next: QueueStatus;
    try {
      next = await (ticket === undefined ? api.joinQueue(eventId) : api.pollQueue(eventId, ticket));
    } catch (error) {
      signal.throwIfAborted();
      if (isUnanswered(error)) {
        place = { ...place, reconnecting: true };
        onWait(place);
        await pause(RECONNECT_MS, signal);
      } else if (ticket !== undefined && (error as ApiError).code === "not_queued") {
        ticket = undefined; // away for too long, so join again
      } else {
        throw error;
      }
      continue;
    }
    signal.throwIfAborted();
    if (next.status === "admitted") {
      const { admission_token: token, admission_expires_at: expires } = next;
      localStorage.setItem(storageKey(eventId), JSON.stringify({ token, expires }));
      return token;
    }
    ticket = next.ticket;
    place = { position: next.position, estimatedWaitSeconds: next.estimated_wait_seconds, reconnecting: false };
    onWait(place);
    await pause(next.poll_after_ms, signal);
  }
}
