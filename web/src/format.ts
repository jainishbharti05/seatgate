import type { Availability, Category, Title } from "./api";

/** 12050 becomes "$120.50". Uses integers only, never a float for money. */
export function money(cents: number): string {
  const dollars = Math.trunc(cents / 100).toLocaleString("en-US");
  return `$${dollars}.${String(cents % 100).padStart(2, "0")}`;
}

/** The same, but 900 becomes "$9". For lists, where most prices are whole. */
export const price = (cents: number) => (cents % 100 === 0 ? money(cents).slice(0, -3) : money(cents));

/**
 * "120.50" becomes 12050, and what isn't an amount becomes undefined. The digits
 * are read as whole numbers, because 1.15 * 100 is not 115.
 */
export function parseMoney(text: string): number | undefined {
  const match = text.trim().match(/^\$?(\d+|\d{1,3}(?:,\d{3})+)(?:\.(\d{1,2}))?$/);
  if (!match) return undefined;
  return Number(match[1]!.replaceAll(",", "")) * 100 + Number((match[2] ?? "").padEnd(2, "0"));
}

/** 272000 becomes "4:32". */
export function countdown(ms: number): string {
  const seconds = Math.max(0, Math.ceil(ms / 1000));
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** In the visitor's own time. For showtimes, use the functions with a time zone. */
export function dateTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { dateStyle: "full", timeStyle: "short" });
}

// Making a formatter is slow, and the home page needs hundreds of dates.
const formatters = new Map<string, Intl.DateTimeFormat>();
function format(iso: string, zone: string | undefined, options: Intl.DateTimeFormatOptions, locale?: string): string {
  const key = JSON.stringify([zone, options, locale]);
  let formatter = formatters.get(key);
  if (!formatter) formatters.set(key, (formatter = new Intl.DateTimeFormat(locale, { ...options, timeZone: zone })));
  return formatter.format(new Date(iso));
}

const CLOCK = { hour: "numeric", minute: "2-digit" } as const;
const DAY = { weekday: "short", day: "numeric", month: "short" } as const;

/** "2026-12-31", the same in every language, to compare and sort days. */
export const dayKey = (iso: string, zone: string) =>
  format(iso, zone, { year: "numeric", month: "2-digit", day: "2-digit" }, "en-CA");

/** The clocks at the venue and here show something else at that moment. */
export function isOtherTime(iso: string, zone: string): boolean {
  const all = { ...DAY, ...CLOCK };
  return format(iso, zone, all) !== format(iso, undefined, all);
}

/** "7:30 PM" at the venue. */
export const clock = (iso: string, zone: string) => format(iso, zone, CLOCK);

/** "Thu, Dec 31" at the venue. */
export const day = (iso: string, zone: string) => format(iso, zone, DAY);

/** The same, but "Today" and "Tomorrow" for those two. */
export function dayName(iso: string, zone: string, now: number): string {
  const key = dayKey(iso, zone);
  if (key === dayKey(new Date(now).toISOString(), zone)) return "Today";
  if (key === dayKey(new Date(now + 24 * 60 * 60 * 1000).toISOString(), zone)) return "Tomorrow";
  return day(iso, zone);
}

/** Day and time at the venue. It names the time zone only if the visitor is in another one. */
export const dayAndTime = (iso: string, zone: string) =>
  format(iso, zone, { ...DAY, ...CLOCK, ...(isOtherTime(iso, zone) && { timeZoneName: "short" }) });

const CATEGORIES: Record<Category, string> = {
  movie: "Movie",
  concert: "Concert",
  comedy: "Comedy",
  theatre: "Theatre",
  sport: "Sports",
};

/** The categories in the order in which people choose from them. */
export const categories = Object.entries(CATEGORIES) as [Category, string][];

export const categoryName = (title: Pick<Title, "category">) => CATEGORIES[title.category];

/** 126 becomes "2 h 6 min". */
export function duration(minutes: number): string {
  const hours = Math.floor(minutes / 60);
  return [hours > 0 && `${hours} h`, minutes % 60 > 0 && `${minutes % 60} min`].filter(Boolean).join(" ");
}

/** What to say about how many seats are left. Nothing while there are plenty. */
export const availabilityLabel: Record<Availability, string> = {
  available: "",
  filling_fast: "Filling fast",
  almost_full: "Almost full",
  sold_out: "Sold out",
};

export function count(n: number, noun: string, plural = noun + "s"): string {
  return `${n} ${n === 1 ? noun : plural}`;
}

/** [5, 6, 7, 9] becomes "seats 5 to 7 and 9". The numbers have to be sorted. */
export function seatNumbers(numbers: number[]): string {
  const runs: number[][] = [];
  for (const n of numbers) {
    const run = runs.at(-1);
    if (run?.at(-1) === n - 1) run.push(n);
    else runs.push([n]);
  }
  const parts = runs.flatMap((run) => (run.length > 2 ? `${run[0]} to ${run.at(-1)}` : run.map(String)));
  const last = parts.pop();
  return `${numbers.length === 1 ? "seat" : "seats"} ${parts.length > 0 ? `${parts.join(", ")} and ${last}` : last}`;
}
