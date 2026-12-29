// The list of events the way a theatre prints its programme: by day, and each
// show once a day with all its times.
import type { Event } from "../../../api/types";
import { categoryName, isOver } from "../../../lib/shows";
import { dayKey } from "../../../lib/time";

export type When = "coming" | "over";

/** The times of one title on one day, earliest first. Never empty. */
export type Show = { titleId: string; times: Event[] };
export type ProgrammeDay = { key: string; shows: Show[] };

const textOf = (e: Event) => `${e.name} ${e.venue} ${e.city} ${categoryName(e)}`.toLowerCase();

/** The next day comes first, and among what is over the last one. Days are those at the venue. */
export function programme(events: Event[], when: When, query: string, now: number): ProgrammeDay[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const found = events
    .filter((e) => isOver(e, now) === (when === "over") && words.every((word) => textOf(e).includes(word)))
    .toSorted((a, b) => Date.parse(a.starts_at) - Date.parse(b.starts_at));
  const days = [...Map.groupBy(found, (e) => dayKey(e.starts_at, e.time_zone))]
    .map(([key, onDay]) => ({
      key,
      shows: [...Map.groupBy(onDay, (e) => e.title_id)].map(([titleId, times]) => ({ titleId, times })),
    }))
    .toSorted((a, b) => a.key.localeCompare(b.key)); // time zones can mix up the order
  return when === "over" ? days.reverse() : days;
}
