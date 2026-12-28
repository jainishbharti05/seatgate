import { ApiError, isUnanswered } from "../../api/http";
import { serverNow } from "../../api/serverClock";
import { api } from "../../api/shop";
import type { QueueStatus } from "../../api/types";
import { browserStorage, tabStorage } from "../../lib/storage";

/** What someone in the waiting room sees. */
export type Place = {
  position?: number; // missing until the server has given one
  queueLength?: number;
  estimatedWaitSeconds?: number;
  /** The server didn't answer the last time. The place is kept there. */
  reconnecting: boolean;
};

const RECONNECT_MS = 3000;

const admissionKey = (eventId: string) => `seatgate-admission-${eventId}`;
// The ticket proves the place if the server loses the queue. It is stored, so
// it survives a reload.
const ticketKey = (eventId: string) => `seatgate-ticket-${eventId}`;

export const forgetAdmission = (eventId: string) => browserStorage.remove(admissionKey(eventId));
export const forgetTicket = (eventId: string) => tabStorage.remove(ticketKey(eventId));

/** An admission that this browser got before and that is still good. */
function savedAdmission(eventId: string): string | undefined {
  const saved = browserStorage.getJson(admissionKey(eventId)) as { token: string; expires: string } | null;
  return saved && Date.parse(saved.expires) > serverNow() ? saved.token : undefined;
}

/** Keeps what the server said, and returns the admission token if there is one. */
function remember(eventId: string, status: QueueStatus): string | undefined {
  if (status.status === "waiting") {
    tabStorage.set(ticketKey(eventId), status.ticket);
    return undefined;
  }
  forgetTicket(eventId);
  const { admission_token: token, admission_expires_at: expires } = status;
  browserStorage.set(admissionKey(eventId), JSON.stringify({ token, expires }));
  return token;
}

/**
 * Returns the admission token if the visitor has one or there is room right
 * now. Otherwise they are in line, or the waiting room didn't answer, and the
 * waiting page takes over. It throws if the server refuses.
 */
export async function enter(eventId: string): Promise<string | undefined> {
  const saved = savedAdmission(eventId);
  if (saved) return saved;
  try {
    return remember(eventId, await api.joinQueue(eventId));
  } catch (error) {
    if (isUnanswered(error)) return undefined;
    throw error;
  }
}

/**
 * Waits until the visitor is admitted. It throws if the server refuses. After
 * the signal it does nothing more, and in particular doesn't join again.
 */
export async function waitForAdmission(eventId: string, onWait: (place: Place) => void, signal: AbortSignal): Promise<void> {
  if (savedAdmission(eventId)) return; // another tab was admitted
  let place: Place = { reconnecting: false };
  for (;;) {
    let pause = RECONNECT_MS;
    const ticket = tabStorage.get(ticketKey(eventId));
    try {
      const status = await (ticket === undefined ? api.joinQueue(eventId) : api.pollQueue(eventId, ticket));
      signal.throwIfAborted();
      if (remember(eventId, status)) return;
      if (status.status === "waiting") {
        place = {
          position: status.position,
          queueLength: status.queue_length,
          estimatedWaitSeconds: status.estimated_wait_seconds,
          reconnecting: false,
        };
        pause = status.poll_after_ms;
      }
    } catch (error) {
      signal.throwIfAborted();
      if (isUnanswered(error)) {
        place = { ...place, reconnecting: true };
        pause = Math.max(pause, (error instanceof ApiError && error.retryAfterMs) || 0);
      } else if (ticket !== undefined && (error as ApiError).code === "not_queued") {
        forgetTicket(eventId); // away for too long, so join again
        continue;
      } else {
        throw error;
      }
    }
    onWait(place);
    await new Promise((resolve) => setTimeout(resolve, pause));
    signal.throwIfAborted();
  }
}
