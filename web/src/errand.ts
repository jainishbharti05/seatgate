// What a visitor wanted to do when they were sent to the waiting page. It is
// kept in the tab, so the waiting page can show it without asking the server,
// and the event page can go on with it afterwards.

import type { Category } from "./api";

export type Errand = {
  seatIds: number[];
  eventName: string;
  category: Category;
  saleStartsAt: string;
  /** The waiting is over, so the event page should hold the seats now. */
  admitted: boolean;
};

const storageKey = (eventId: string) => `seatgate-errand-${eventId}`;

export const saveErrand = (eventId: string, errand: Errand) =>
  sessionStorage.setItem(storageKey(eventId), JSON.stringify(errand));

export function readErrand(eventId: string): Errand | undefined {
  try {
    return JSON.parse(sessionStorage.getItem(storageKey(eventId)) ?? "") as Errand;
  } catch {
    return undefined;
  }
}

export const forgetErrand = (eventId: string) => sessionStorage.removeItem(storageKey(eventId));

export const eventPath = (eventId: string) => `/events/${eventId}`;
export const waitingPath = (eventId: string) => `/events/${eventId}/wait`;
