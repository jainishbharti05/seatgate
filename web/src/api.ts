// The API described in docs/openapi.yaml.

export type User = { id: string; email: string };

export type Event = {
  id: string;
  name: string;
  venue: string;
  starts_at: string;
  sale_starts_at: string;
  max_seats_per_hold: number;
};

export type Seat = { id: number; number: number; state: "available" | "held" | "sold" };

export type Section = {
  id: number;
  name: string;
  price_cents: number;
  rows: { label: string; seats: Seat[] }[];
};

/** Pairs of a seat's id and its state, as the live seat map sends them. */
export type SeatStates = [seatId: number, state: Seat["state"]][];

export type SeatMap = { event_id: string; sections: Section[] };

export type Hold = {
  id: string;
  event_id: string;
  status: "active" | "paying" | "booked" | "released" | "expired";
  seat_ids: number[];
  total_cents: number;
  expires_at: string;
  /** From the moment the card is authorized. Only "confirmed" means sold. */
  booking?: { id: string; status: "pending_capture" | "confirmed" | "capture_failed" };
};

export type QueueStatus =
  | { status: "admitted"; admission_token: string; admission_expires_at: string }
  | {
      status: "waiting";
      position: number;
      queue_length: number;
      /** Missing before the sale opens and while nobody is let in. */
      estimated_wait_seconds?: number;
      poll_after_ms: number;
      ticket: string;
    };

export type Checkout = { client_secret: string; amount_cents: number; expires_at: string };

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details: { hold_id?: string } = {},
  ) {
    super(message);
  }
}

/** True when we don't know whether the server did what we asked. */
export function isUnanswered(error: unknown): boolean {
  return !(error instanceof ApiError) || error.status >= 500;
}

const RETRY_DELAYS_MS = [500, 1500];

/**
 * Sends a request, and sends it again if no clear answer comes back. That is
 * safe for every call in this file: creating a hold and starting checkout
 * carry an idempotency key, and the others have the same effect once or many times.
 */
async function request<T>(method: string, path: string, body?: unknown, headers?: Record<string, string>): Promise<T> {
  for (let attempt = 0; ; attempt++) {
    try {
      return await send<T>(method, path, body, headers);
    } catch (error) {
      const delay = RETRY_DELAYS_MS[attempt];
      if (delay === undefined || !isUnanswered(error)) throw error;
      await new Promise((resolve) => setTimeout(resolve, delay));
    }
  }
}

async function send<T>(method: string, path: string, body?: unknown, headers?: Record<string, string>): Promise<T> {
  const response = await fetch("/api" + path, {
    method,
    headers: body === undefined ? headers : { "Content-Type": "application/json", ...headers },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(10_000),
  });
  learnServerTime(response);
  if (response.status === 204) return undefined as T;
  if (response.ok) return (await response.json()) as T;

  // A proxy in between can answer with something that isn't our JSON.
  const failure = await response.json().then(
    (json) => json?.error,
    () => undefined,
  );
  throw new ApiError(
    response.status,
    failure?.code ?? "unavailable",
    failure?.message ?? "The service is not answering.",
    failure?.details,
  );
}

let serverAheadMs = 0;

function learnServerTime(response: Response) {
  const date = Date.parse(response.headers.get("Date") ?? "");
  // The header has whole seconds, so on average it is half a second behind.
  if (!Number.isNaN(date)) serverAheadMs = date + 500 - Date.now();
}

/** The server's clock. A timer must not depend on how the visitor's is set. */
export const serverNow = () => Date.now() + serverAheadMs;

const id = encodeURIComponent;

/** For an EventSource, which makes its own requests. */
export const seatStreamUrl = (eventId: string) => `/api/events/${id(eventId)}/seats/stream`;

export const api = {
  getSession: () => request<User>("GET", "/session"),
  signIn: (email: string) => request<User>("POST", "/session", { email }),
  signOut: () => request<void>("DELETE", "/session"),
  listEvents: () => request<{ events: Event[] }>("GET", "/events").then((r) => r.events),
  getEvent: (eventId: string) => request<Event>("GET", `/events/${id(eventId)}`),
  getSeats: (eventId: string) => request<SeatMap>("GET", `/events/${id(eventId)}/seats`),
  joinQueue: (eventId: string) => request<QueueStatus>("POST", `/events/${id(eventId)}/queue`),
  pollQueue: (eventId: string, ticket: string) =>
    request<QueueStatus>("GET", `/events/${id(eventId)}/queue`, undefined, { "X-Queue-Ticket": ticket }),
  leaveQueue: (eventId: string) => request<void>("DELETE", `/events/${id(eventId)}/queue`),
  createHold: (eventId: string, seatIds: number[], idempotencyKey: string, admission: string) =>
    request<Hold>("POST", `/events/${id(eventId)}/holds`, { seat_ids: seatIds }, {
      "Idempotency-Key": idempotencyKey,
      "X-Admission-Token": admission,
    }),
  getHold: (holdId: string) => request<Hold>("GET", `/holds/${id(holdId)}`),
  checkout: (holdId: string, idempotencyKey: string) =>
    request<Checkout>("POST", `/holds/${id(holdId)}/checkout`, undefined, { "Idempotency-Key": idempotencyKey }),
  releaseHold: (holdId: string) => request<void>("DELETE", `/holds/${id(holdId)}`),
};
