// What a visitor wanted to do when they were sent to the waiting page. It is
// kept in the tab, so the waiting page can show it without asking the server,
// and the event page can go on with it afterwards.
import type { Category } from "../../api/types";
import { tabStorage } from "../../lib/storage";

export type Errand = {
  seatIds: number[];
  eventName: string;
  category: Category;
  artwork: string;
  saleStartsAt: string;
  /** The waiting is over, so the event page should hold the seats now. */
  admitted: boolean;
};

const storageKey = (eventId: string) => `seatgate-errand-${eventId}`;

export const saveErrand = (eventId: string, errand: Errand) => tabStorage.set(storageKey(eventId), JSON.stringify(errand));

export const readErrand = (eventId: string) => (tabStorage.getJson(storageKey(eventId)) as Errand | null) ?? undefined;

export const forgetErrand = (eventId: string) => tabStorage.remove(storageKey(eventId));
