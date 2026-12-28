// The calls that only the admin pages need.
import { id, request } from "./http";
import type { Event, NewEvent, ScanAnswer, Stats } from "./types";

export const adminApi = {
  checkSession: () => request<void>("GET", "/admin/session"),
  signIn: (username: string, password: string) => request<void>("POST", "/admin/session", { username, password }),
  signOut: () => request<void>("DELETE", "/admin/session"),
  createEvent: (event: NewEvent) => request<Event>("POST", "/admin/events", event),
  setRate: (eventId: string, admitPerMinute: number) =>
    request<Event>("PATCH", `/admin/events/${id(eventId)}`, { admit_per_minute: admitPerMinute }),
  /** The id is new each time a ticket is shown. With the same id, the same answer comes again. */
  scanTicket: (eventId: string, scanId: string, code: string) =>
    request<ScanAnswer>("POST", `/admin/events/${id(eventId)}/scans`, { id: scanId, code }),
  getStats: (eventId: string) => request<Stats>("GET", `/admin/events/${id(eventId)}/stats`),
};
