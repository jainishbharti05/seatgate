import { expect, test } from "vitest";
import type { Event } from "../../../api/types";
import { programme, type ProgrammeDay } from "./programme";

const NOW = Date.parse("2026-12-30T12:00:00Z");

const event = (id: string, name: string, starts_at: string, part: Partial<Event> = {}) =>
  ({ id, title_id: name, name, category: "movie", venue: "Regent", city: "Mumbai", time_zone: "Asia/Kolkata", starts_at, ...part }) as Event;

const events = [
  event("late", "Train", "2026-12-31T15:00:00Z"),
  event("early", "Train", "2026-12-31T06:00:00Z", { venue: "Seaside" }),
  event("other", "Lift", "2026-12-31T09:00:00Z", { category: "comedy" }),
  event("running", "Lift", "2026-12-30T09:00:00Z"),
  event("yesterday", "Lift", "2026-12-29T09:00:00Z"),
  event("before", "Lift", "2026-12-28T09:00:00Z"),
];

const ids = (days: ProgrammeDay[]) => days.map((day) => day.shows.map((show) => show.times.map((e) => e.id)));

test("a day has each show once with all its times", () => {
  expect(ids(programme(events, "coming", "", NOW))).toEqual([[["running"]], [["early", "late"], ["other"]]]);
});

test("what is over is apart, and the last day comes first", () => {
  expect(ids(programme(events, "over", "", NOW))).toEqual([[["yesterday"]], [["before"]]]);
});

test("every word has to be in the name, the venue, the city or the category", () => {
  expect(ids(programme(events, "coming", " seaside TRAIN", NOW))).toEqual([[["early"]]]);
  expect(ids(programme(events, "coming", "comedy", NOW))).toEqual([[["other"]]]);
  expect(programme(events, "coming", "train delhi", NOW)).toEqual([]);
});

test("a day is the one at the venue, also when that changes the order", () => {
  const days = programme([
    event("new york", "Train", "2027-01-01T02:00:00Z", { time_zone: "America/New_York" }),
    event("mumbai", "Train", "2026-12-31T19:00:00Z"),
  ], "coming", "", NOW);
  expect(days.map((day) => day.key)).toEqual(["2026-12-31", "2027-01-01"]);
});
