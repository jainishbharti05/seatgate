import { expect, test } from "vitest";
import type { ListedShowtime, ListedTitle } from "../../api/types";
import { busiestCity, find, NO_FILTERS, pickFeatured, readFilters, writeFilters } from "./listing";

const NOW = Date.parse("2027-01-04T06:00:00Z");
const showtime = (extra: Partial<ListedShowtime>): ListedShowtime => ({
  event_id: "e", starts_at: "2027-01-05T14:00:00Z", sale_starts_at: "2027-01-01T00:00:00Z", from_cents: 2000,
  availability: "available", venue: "Main Hall", city: "Mumbai", time_zone: "Asia/Kolkata", ...extra,
});
const title = (name: string, ...showtimes: ListedShowtime[]): ListedTitle => ({
  id: name, name, category: "concert", artwork: "", poster_url: "", tmdb_id: null, description: "", languages: ["Hindi"],
  duration_minutes: 90, min_age: 0, showtimes,
});
const names = (found: { title: ListedTitle }[]) => found.map((f) => f.title.name);

const sold = title("Sold out", showtime({ availability: "sold_out" }));
const cheap = title("Cheap", showtime({ from_cents: 900, starts_at: "2027-01-06T14:00:00Z" }), showtime({ city: "Delhi" }));
const later = title("Later", showtime({ sale_starts_at: "2027-01-10T00:00:00Z" }));
const all = [sold, cheap, later];

test("filters survive in the address, and nonsense in it is ignored", () => {
  const filters = { ...NO_FILTERS, category: "comedy", day: "2027-01-05", maxPrice: 2500, query: "two words" } as const;
  expect(readFilters(writeFilters(filters))).toEqual(filters);
  expect(writeFilters(NO_FILTERS)).toBe("");
  expect(readFilters("?category=opera&price=7")).toEqual(NO_FILTERS);
});

test("what is on sale and what comes later are apart", () => {
  expect(names(find(all, "Mumbai", NO_FILTERS, "on sale", NOW))).toEqual(["Sold out", "Cheap"]);
  expect(names(find(all, "Mumbai", NO_FILTERS, "coming soon", NOW))).toEqual(["Later"]);
});

test("a title keeps only the showtimes that fit", () => {
  const found = find(all, "Mumbai", { ...NO_FILTERS, maxPrice: 1000 }, "on sale", NOW);
  expect(names(found)).toEqual(["Cheap"]);
  expect(found[0]!.showtimes).toHaveLength(1);
});

test("the day doesn't hide what isn't on sale yet, but a search does", () => {
  expect(names(find(all, "Mumbai", { ...NO_FILTERS, day: "2027-01-06" }, "coming soon", NOW))).toEqual(["Later"]);
  expect(names(find(all, "Mumbai", { ...NO_FILTERS, query: "cheap" }, "coming soon", NOW))).toEqual([]);
});

test("the show at the top can still be booked", () => {
  expect(pickFeatured(find(all, "Mumbai", NO_FILTERS, "on sale", NOW))?.title.name).toBe("Cheap");
  expect(pickFeatured(find([sold], "Mumbai", NO_FILTERS, "on sale", NOW))).toBeUndefined();
});

test("a visitor starts in the city with the most shows", () => {
  expect(busiestCity(all)).toBe("Mumbai");
  expect(busiestCity([])).toBe("");
});
