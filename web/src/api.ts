// The API described in docs/openapi.yaml.

export type User = { id: string; email: string };

export type Category = "movie" | "concert" | "comedy" | "theatre" | "sport";

export type Title = {
  id: string;
  name: string;
  category: Category;
  /** A drawing in artwork.tsx. Empty means the one of the category. */
  artwork: string;
  /** Empty when there is only the drawing. */
  poster_url: string;
  /** Null when it isn't from TMDB. */
  tmdb_id: number | null;
  description: string;
  languages: string[];
  /** Null when not known. */
  duration_minutes: number | null;
  /** 0 means everyone, null not known. */
  min_age: number | null;
};

/** Roughly how much is sold, and up to 10 seconds old. */
export type Availability = "available" | "filling_fast" | "almost_full" | "sold_out";

export type Showtime = {
  event_id: string;
  starts_at: string;
  sale_starts_at: string;
  /** The cheapest seat. */
  from_cents: number;
  availability: Availability;
};

export type ListedShowtime = Showtime & { venue: string; city: string; time_zone: string };

/** A title in the list on the home page. */
export type ListedTitle = Title & { showtimes: ListedShowtime[] };

export type Venue = {
  id: string;
  name: string;
  city: string;
  address: string;
  time_zone: string;
  showtimes: Showtime[];
};

export type TitleWithVenues = Title & { venues: Venue[] };

/** One showtime of a title, with its own seats and waiting room. */
export type Event = {
  id: string;
  title_id: string;
  name: string;
  category: Category;
  artwork: string;
  poster_url: string;
  tmdb_id: number | null;
  venue: string;
  city: string;
  /** Of the venue. */
  time_zone: string;
  starts_at: string;
  /** Until then, an order can be cancelled. */
  cancel_until: string;
  sale_starts_at: string;
  /** How many people the waiting room lets in. */
  admit_per_minute: number;
  max_seats_per_hold: number;
  /** What one person can have in all of their orders together. */
  max_seats_per_user: number;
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
  booking?: { id: string; status: "pending_capture" | "confirmed" | "capture_failed" | "canceled" };
};

export type OrderedSeat = {
  id: number;
  section: string;
  row: string;
  number: number;
  /** Only in a single order, and only once it is confirmed. */
  ticket?: { code: string; /** Rows of squares, "1" for black. */ qr: string[] };
};

/** What the API calls a booking. */
export type Order = {
  id: string;
  status: "pending_capture" | "confirmed" | "capture_failed" | "canceled";
  event: Event;
  seats: OrderedSeat[];
  total_cents: number;
  created_at: string;
  /** Only when cancelled, like the refund. */
  canceled_at?: string;
  /** Missing if nothing was paid. */
  refund?: "pending" | "done";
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

export type NewEvent = {
  /** Chosen here, so that sending the same event twice creates one. */
  id: string;
  name: string;
  category: Category;
  /** The next four are only used for a title that is new. */
  description: string;
  languages: string[];
  duration_minutes: number | null;
  min_age: number;
  venue: string;
  city: string;
  /** These two are only used for a venue that is new. */
  address: string;
  time_zone: string;
  starts_at: string;
  sale_starts_at: string;
  admit_per_minute: number;
  sections: { name: string; price_cents: number; rows: number; seats_per_row: number }[];
};

export type Stats = {
  /** Null while Redis is down, like admitted_active. */
  queue_length: number | null;
  admitted_active: number | null;
  admit_per_minute: number;
  seats: Record<Seat["state"], number>;
  revenue_cents: number;
};

/** What the gate says about a ticket. Only "admitted" lets someone in. */
export type ScanAnswer =
  | { result: "admitted" | "already_used"; seat: { section: string; row: string; number: number }; used_at: string }
  | { result: "other_event"; /** Where the ticket belongs. */ event: Event }
  | { result: "not_valid" };

export type Checkout = { client_secret: string; amount_cents: number; expires_at: string };

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details: { hold_id?: string; limit?: number; booked?: number } = {},
    /** How long the server wants us to wait before we ask again. */
    readonly retryAfterMs?: number,
  ) {
    super(message);
  }
}

/** The server refused, because this visitor or everyone together asks too much. */
export const isTooMany = (error: unknown): error is ApiError => error instanceof ApiError && error.status === 429;

/**
 * True when the server didn't decide about what we asked, so the same request
 * can still succeed later. Without an answer, it may even have done it.
 */
export function isUnanswered(error: unknown): boolean {
  return !(error instanceof ApiError) || error.status >= 500 || isTooMany(error);
}

const RETRY_DELAYS_MS = [500, 1500];
// How long a visitor can look at "One moment…" while the server says to wait.
const LONGEST_WAIT_MS = 15_000;

/**
 * Sends a request, and sends it again if no clear answer comes back or the
 * server says to come back later. That is safe for every call in this file:
 * creating a hold and starting checkout carry an idempotency key, a new event, a
 * sign-in code and a scan at the gate have their id, and most others have the same effect once or many
 * times. Only a code for signing in works once. If that answer gets lost, the
 * visitor has to ask for a new code.
 */
async function request<T>(method: string, path: string, body?: unknown, headers?: Record<string, string>): Promise<T> {
  const start = Date.now();
  for (let lost = 0; ; ) {
    try {
      return await send<T>(method, path, body, headers);
    } catch (error) {
      if (!isUnanswered(error)) throw error;
      let delay = RETRY_DELAYS_MS[lost];
      if (isTooMany(error)) {
        // Up to half a second more, so that not everyone comes back together.
        delay = (error.retryAfterMs ?? 1000) + Math.random() * 500;
        if (Date.now() + delay > start + LONGEST_WAIT_MS) throw error;
      } else {
        lost++;
      }
      if (delay === undefined) throw error;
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
    Number(response.headers.get("Retry-After")) * 1000 || undefined,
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
  /** Sends a code to this address. The id is new for each code, and signIn needs it. */
  requestCode: (codeId: string, email: string) => request<void>("POST", "/session/code", { id: codeId, email }),
  signIn: (codeId: string, code: string) => request<User>("POST", "/session", { id: codeId, code }),
  signOut: () => request<void>("DELETE", "/session"),
  listTitles: () => request<{ titles: ListedTitle[] }>("GET", "/titles").then((r) => r.titles),
  getTitle: (titleId: string) => request<TitleWithVenues>("GET", `/titles/${id(titleId)}`),
  listEvents: () => request<{ events: Event[] }>("GET", "/events").then((r) => r.events),
  getEvent: (eventId: string) => request<Event>("GET", `/events/${id(eventId)}`),
  getSeats: (eventId: string) => request<SeatMap>("GET", `/events/${id(eventId)}/seats`),
  /** A few good groups of free seats side by side, in random order. */
  suggestSeats: (eventId: string, count: number, sectionId?: number) =>
    request<{ groups: number[][] }>("GET", `/events/${id(eventId)}/seats/together?count=${count}${sectionId ? `&section_id=${sectionId}` : ""}`)
      .then((r) => r.groups),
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
  listOrders: () => request<{ bookings: Order[] }>("GET", "/bookings").then((r) => r.bookings),
  getOrder: (orderId: string) => request<Order>("GET", `/bookings/${id(orderId)}`),
  /** All its seats together. Cancelling again gives the same answer. */
  cancelOrder: (orderId: string) => request<Order>("POST", `/bookings/${id(orderId)}/cancel`),
  releaseHold: (holdId: string) => request<void>("DELETE", `/holds/${id(holdId)}`),

  checkAdmin: () => request<void>("GET", "/admin/session"),
  signInAdmin: (username: string, password: string) => request<void>("POST", "/admin/session", { username, password }),
  signOutAdmin: () => request<void>("DELETE", "/admin/session"),
  createEvent: (event: NewEvent) => request<Event>("POST", "/admin/events", event),
  setRate: (eventId: string, admitPerMinute: number) =>
    request<Event>("PATCH", `/admin/events/${id(eventId)}`, { admit_per_minute: admitPerMinute }),
  /** The id is new each time a ticket is shown. With the same id, the same answer comes again. */
  scanTicket: (eventId: string, scanId: string, code: string) =>
    request<ScanAnswer>("POST", `/admin/events/${id(eventId)}/scans`, { id: scanId, code }),
  getStats: (eventId: string) => request<Stats>("GET", `/admin/events/${id(eventId)}/stats`),
};
