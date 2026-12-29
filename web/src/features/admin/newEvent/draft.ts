// A new event while it is being typed. All of it is text, as in the fields.
import type { Category, Event, NewEvent } from "../../../api/types";
import { parseMoney } from "../../../lib/money";

/** The key tells a section apart while its name changes. */
export type SectionDraft = { key: number; name: string; price: string; rows: string; seatsPerRow: string };

export type Draft = {
  name: string;
  category: Category;
  description: string;
  languages: string;
  duration: string;
  minAge: string;
  venue: string;
  city: string;
  address: string;
  startsAt: string;
  saleStartsAt: string;
  rate: string;
  sections: SectionDraft[];
};

export const MOST_SECTIONS = 20;
/** For the rows, and for the seats in one of them. */
export const MOST_IN_SECTION = 50;

const DAY_MS = 24 * 60 * 60 * 1000;

/** The value of a datetime-local field, which is in the time zone of the browser. */
function localTime(ms: number): string {
  const offset = new Date(ms).getTimezoneOffset() * 60_000;
  return new Date(ms - offset).toISOString().slice(0, 16);
}

const newSection = (key: number, name: string): SectionDraft => ({ key, name, price: "50.00", rows: "10", seatsPerRow: "20" });

export const newDraft = (now: number): Draft => ({
  name: "", category: "concert", description: "", languages: "", duration: "", minAge: "0",
  venue: "", city: "", address: "",
  startsAt: localTime(now + 30 * DAY_MS), saleStartsAt: localTime(now), rate: "100",
  sections: [newSection(0, "Floor")],
});

export const addSection = (sections: SectionDraft[]): SectionDraft[] =>
  [...sections, newSection(Math.max(...sections.map((s) => s.key)) + 1, "")];

/** Turns what was typed into an event. A string says what is wrong with it. */
export function readDraft(draft: Draft): Omit<NewEvent, "id"> | string {
  const sections: NewEvent["sections"] = [];
  for (const s of draft.sections) {
    const cents = parseMoney(s.price);
    if (cents === undefined) return `${s.price} is not a price. Write it like 45.00.`;
    sections.push({ name: s.name, price_cents: cents, rows: Number(s.rows), seats_per_row: Number(s.seatsPerRow) });
  }
  return {
    name: draft.name,
    category: draft.category,
    description: draft.description,
    languages: draft.languages.split(",").map((name) => name.trim()).filter(Boolean),
    duration_minutes: Number(draft.duration) || null,
    min_age: Number(draft.minAge),
    venue: draft.venue,
    city: draft.city,
    address: draft.address,
    time_zone: Intl.DateTimeFormat().resolvedOptions().timeZone,
    starts_at: new Date(draft.startsAt).toISOString(),
    sale_starts_at: new Date(draft.saleStartsAt).toISOString(),
    admit_per_minute: Number(draft.rate),
    sections,
  };
}

/** What a number field can hold while someone types becomes a number that can be drawn. */
const inHall = (text: string) => Math.min(MOST_IN_SECTION, Math.max(0, Math.floor(Number(text)) || 0));

/** The size of a section, and what it brings in if every seat is sold. */
export function sizeOf(section: SectionDraft) {
  const rows = inHall(section.rows);
  const seatsPerRow = inHall(section.seatsPerRow);
  const seats = rows * seatsPerRow;
  return { rows, seatsPerRow, seats, cents: seats * (parseMoney(section.price) ?? 0) };
}

const same = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase();

/** An event of the title that the draft would get another showtime of. The server compares the same way. */
export const sameTitle = (events: Event[], { name, category }: Pick<Draft, "name" | "category">) =>
  events.find((e) => e.category === category && same(e.name, name));

export const isKnownVenue = (events: Event[], { venue, city }: Pick<Draft, "venue" | "city">) =>
  events.some((e) => same(e.venue, venue) && same(e.city, city));

/** The city of a venue that we know, or nothing if there are venues with that name in several. */
export function cityOf(events: Event[], venue: string): string | undefined {
  const cities = new Set(events.filter((e) => same(e.venue, venue)).map((e) => e.city));
  return cities.size === 1 ? [...cities][0] : undefined;
}
