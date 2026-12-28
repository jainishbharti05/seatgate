import { expect, test } from "vitest";
import { countdown, dayKey, duration } from "./time";

test("a countdown rounds up, so that it only says 0:00 at the end", () => {
  expect([272_000, 59_001, 1, 0, -5000].map(countdown)).toEqual(["4:32", "1:00", "0:01", "0:00", "0:00"]);
});

test("a length has only the parts that it needs", () => {
  expect([126, 120, 45].map(duration)).toEqual(["2 h 6 min", "2 h", "45 min"]);
});

test("a day is the one at the venue", () => {
  const late = "2026-12-31T20:00:00Z";
  expect(dayKey(late, "Asia/Kolkata")).toBe("2027-01-01");
  expect(dayKey(late, "America/New_York")).toBe("2026-12-31");
});
