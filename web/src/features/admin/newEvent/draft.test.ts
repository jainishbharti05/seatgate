import { expect, test } from "vitest";
import type { Event } from "../../../api/types";
import { addSection, cityOf, isKnownVenue, newDraft, readDraft, sameTitle, sizeOf } from "./draft";

const NOW = Date.parse("2026-12-30T12:00:00Z");
const section = { key: 0, name: "Floor", price: "120.50", rows: "2", seatsPerRow: "4" };

test("what was typed becomes an event", () => {
  const event = readDraft({ ...newDraft(NOW), languages: "Hindi, , English ", duration: "", sections: [section] });
  expect(event).toMatchObject({
    languages: ["Hindi", "English"],
    duration_minutes: null,
    sale_starts_at: "2026-12-30T12:00:00.000Z",
    admit_per_minute: 100,
    sections: [{ name: "Floor", price_cents: 12050, rows: 2, seats_per_row: 4 }],
  });
});

test("a price that can't be read is named", () => {
  expect(readDraft({ ...newDraft(NOW), sections: [{ ...section, price: "12,5" }] })).toBe("12,5 is not a price. Write it like 45.00.");
});

test("a half-typed section has a size that can be drawn", () => {
  expect(sizeOf(section)).toEqual({ rows: 2, seatsPerRow: 4, seats: 8, cents: 96400 });
  expect(sizeOf({ ...section, rows: "" })).toMatchObject({ rows: 0, seats: 0, cents: 0 });
  expect(sizeOf({ ...section, rows: "-3", price: "x" })).toMatchObject({ rows: 0, cents: 0 });
  expect(sizeOf({ ...section, rows: "9999", seatsPerRow: "1.5" })).toMatchObject({ rows: 50, seatsPerRow: 1 });
});

test("a new section never gets the key of another one", () => {
  const three = addSection(addSection([section]));
  expect(addSection([three[0]!, three[2]!]).map((s) => s.key)).toEqual([0, 2, 3]);
});

test("titles and venues are known by name, however it is written", () => {
  const events = [
    { name: "Slow Train", category: "movie", venue: "Regent", city: "Mumbai" },
    { name: "Lift", category: "movie", venue: "Regent", city: "Delhi" },
    { name: "Lift", category: "movie", venue: "Lantern", city: "Delhi" },
  ] as Event[];
  expect(sameTitle(events, { name: " slow TRAIN", category: "movie" })).toBe(events[0]);
  expect(sameTitle(events, { name: "Slow Train", category: "comedy" })).toBeUndefined();
  expect(isKnownVenue(events, { venue: "regent", city: "delhi " })).toBe(true);
  expect(isKnownVenue(events, { venue: "Lantern", city: "Mumbai" })).toBe(false);
  expect(cityOf(events, "lantern")).toBe("Delhi");
  expect(cityOf(events, "Regent")).toBeUndefined();
});
