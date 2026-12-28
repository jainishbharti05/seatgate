import type { Category, Title } from "./api";

/** 12050 becomes "$120.50". Uses integers only, never a float for money. */
export function money(cents: number): string {
  const dollars = Math.trunc(cents / 100).toLocaleString("en-US");
  return `$${dollars}.${String(cents % 100).padStart(2, "0")}`;
}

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

export function dateTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { dateStyle: "full", timeStyle: "short" });
}

const CATEGORIES: Record<Category, string> = {
  movie: "Movie",
  concert: "Concert",
  comedy: "Comedy",
  theatre: "Theatre",
  sport: "Sports",
};

/** The categories in the order in which people choose from them. */
export const categories = Object.entries(CATEGORIES) as [Category, string][];

/** "Movie, 126 min, Hindi, English, 7 and over", without what is not known. */
export function facts(title: Title): string {
  return [
    CATEGORIES[title.category],
    title.duration_minutes && `${title.duration_minutes} min`,
    ...title.languages,
    title.min_age > 0 && `${title.min_age} and over`,
  ].filter(Boolean).join(", ");
}

export function count(n: number, noun: string, plural = noun + "s"): string {
  return `${n} ${n === 1 ? noun : plural}`;
}
