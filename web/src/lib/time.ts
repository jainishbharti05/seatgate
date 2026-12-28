/** 272000 becomes "4:32". */
export function countdown(ms: number): string {
  const seconds = Math.max(0, Math.ceil(ms / 1000));
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** 126 becomes "2 h 6 min". */
export function duration(minutes: number): string {
  const hours = Math.floor(minutes / 60);
  return [hours > 0 && `${hours} h`, minutes % 60 > 0 && `${minutes % 60} min`].filter(Boolean).join(" ");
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

const isToday = (iso: string, zone: string, now: number) => dayKey(iso, zone) === dayKey(new Date(now).toISOString(), zone);

/** "Today, 7:30 PM" or "Thu, Dec 31, 7:30 PM" at the venue. */
export const dayOrToday = (iso: string, zone: string, now: number) =>
  isToday(iso, zone, now) ? `Today, ${clock(iso, zone)}` : `${day(iso, zone)}, ${clock(iso, zone)}`;

/** "today" or "Thursday, December 31" at the venue. */
export const longDayOrToday = (iso: string, zone: string, now: number) =>
  isToday(iso, zone, now) ? "today" : format(iso, zone, { weekday: "long", day: "numeric", month: "long" });

/** What a small calendar tile shows: "Thu" or "Today", "31" and "December". */
export const dayParts = (iso: string, zone: string, now: number) => ({
  name: isToday(iso, zone, now) ? "Today" : format(iso, zone, { weekday: "short" }),
  number: format(iso, zone, { day: "numeric" }, "en-US"),
  month: format(iso, zone, { month: "long" }),
});

/** Day and time at the venue. It names the time zone only if the visitor is in another one. */
export const dayAndTime = (iso: string, zone: string) =>
  format(iso, zone, { ...DAY, ...CLOCK, ...(isOtherTime(iso, zone) && { timeZoneName: "short" }) });
