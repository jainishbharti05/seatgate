import { expect, test } from "vitest";
import { count, seatNumbers } from "./text";

test("one is singular and everything else plural", () => {
  expect([0, 1, 2].map((n) => count(n, "seat"))).toEqual(["0 seats", "1 seat", "2 seats"]);
  expect(count(2, "person", "people")).toBe("2 people");
});

test("seats next to each other are written as a range", () => {
  expect(seatNumbers([4])).toBe("seat 4");
  expect(seatNumbers([4, 5])).toBe("seats 4 and 5");
  expect(seatNumbers([5, 6, 7, 9])).toBe("seats 5 to 7 and 9");
  expect(seatNumbers([1, 3, 5, 6, 7])).toBe("seats 1, 3 and 5 to 7");
});
