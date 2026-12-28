// What the home page shows for the visitor's city and filters. The whole list is
// small and already in the browser, so choosing a filter asks the server nothing.
import type { Category, ListedShowtime, ListedTitle } from "./api";
import { dayKey } from "./format";

export type Filters = {
  /** Not on sale yet, instead of on sale. */
  soon: boolean;
  category: Category | "";
  /** Like 2026-12-31, in the time of the venue. */
  day: string;
  language: string;
  /** In cents. 0 means any price. */
  maxPrice: number;
  query: string;
};

export const NO_FILTERS: Filters = { soon: false, category: "", day: "", language: "", maxPrice: 0, query: "" };

export const MAX_PRICES = [1000, 2500, 5000];

const CATEGORIES: readonly string[] = ["movie", "concert", "comedy", "theatre", "sport"] satisfies Category[];

/** The filters are in the address, so a reload, a link and "back" keep them. */
export function readFilters(search: string): Filters {
  const params = new URLSearchParams(search);
  const text = (name: string) => params.get(name) ?? "";
  const price = Number(text("price"));
  return {
    soon: params.has("soon"),
    category: CATEGORIES.includes(text("category")) ? (text("category") as Category) : "",
    day: text("day"),
    language: text("language"),
    maxPrice: MAX_PRICES.includes(price) ? price : 0,
    query: text("q"),
  };
}

export function writeFilters(filters: Filters): string {
  const params = new URLSearchParams();
  if (filters.soon) params.set("soon", "1");
  if (filters.category) params.set("category", filters.category);
  if (filters.day) params.set("day", filters.day);
  if (filters.language) params.set("language", filters.language);
  if (filters.maxPrice) params.set("price", String(filters.maxPrice));
  if (filters.query.trim()) params.set("q", filters.query.trim());
  return params.size > 0 ? `?${params}` : "";
}

export const isOnSale = (showtime: { sale_starts_at: string }, now: number) => Date.parse(showtime.sale_starts_at) <= now;

const byName = (a: string, b: string) => a.localeCompare(b);

export const citiesOf = (titles: ListedTitle[]) =>
  [...new Set(titles.flatMap((t) => t.showtimes.map((s) => s.city)))].sort(byName);

/** The city with the most to see, for someone who has not chosen one. */
export function busiestCity(titles: ListedTitle[]): string {
  const titlesIn = new Map<string, number>();
  for (const title of titles) {
    for (const city of new Set(title.showtimes.map((s) => s.city))) titlesIn.set(city, (titlesIn.get(city) ?? 0) + 1);
  }
  return [...titlesIn].sort((a, b) => b[1] - a[1] || byName(a[0], b[0]))[0]?.[0] ?? "";
}

export type Found = { title: ListedTitle; showtimes: ListedShowtime[] };

/** The titles in this city that fit, soonest first, each with only the showtimes that fit. */
export function find(titles: ListedTitle[], city: string, filters: Filters, now: number): Found[] {
  const words = filters.query.toLowerCase().split(/\s+/).filter(Boolean);
  const found: Found[] = [];
  for (const title of titles) {
    if (filters.category && title.category !== filters.category) continue;
    if (filters.language && !title.languages.includes(filters.language)) continue;
    const showtimes = title.showtimes.filter((s) => {
      if (s.city !== city || isOnSale(s, now) === filters.soon) return false;
      if (filters.maxPrice && s.from_cents > filters.maxPrice) return false;
      if (filters.day && dayKey(s.starts_at, s.time_zone) !== filters.day) return false;
      const text = `${title.name} ${s.venue}`.toLowerCase();
      return words.every((word) => text.includes(word));
    });
    if (showtimes.length > 0) found.push({ title, showtimes });
  }
  // The api sorts by the first showtime in any city.
  return found.sort((a, b) => Date.parse(a.showtimes[0]!.starts_at) - Date.parse(b.showtimes[0]!.starts_at));
}

/** One showtime for each day on which something plays, soonest first. */
export function daysOf(found: Found[], most: number): ListedShowtime[] {
  const days = new Map<string, ListedShowtime>();
  const all = found.flatMap((f) => f.showtimes).sort((a, b) => Date.parse(a.starts_at) - Date.parse(b.starts_at));
  for (const s of all) {
    const key = dayKey(s.starts_at, s.time_zone);
    if (!days.has(key)) days.set(key, s);
  }
  return [...days.values()].slice(0, most);
}

export const languagesOf = (found: Found[]) => [...new Set(found.flatMap((f) => f.title.languages))].sort(byName);

const CITY_KEY = "seatgate-city";

export function rememberedCity(): string {
  try {
    return localStorage.getItem(CITY_KEY) ?? "";
  } catch {
    return "";
  }
}

export function rememberCity(city: string) {
  try {
    localStorage.setItem(CITY_KEY, city);
  } catch {
    // Without storage the choice lasts until the page is left.
  }
}
