// The calls that shoppers need. The waiting page loads this too, so what only
// admins need is in admin.ts.
import { id, request } from "./http";
import type { Checkout, Event, Hold, ListedTitle, Order, QueueStatus, SeatMap, TitleWithVenues, User } from "./types";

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
};
