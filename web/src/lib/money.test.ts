import { expect, test } from "vitest";
import { money, parseMoney, price } from "./money";

test("cents are shown as dollars", () => {
  expect([0, 5, 950, 12050, 120000].map(money)).toEqual(["$0.00", "$0.05", "$9.50", "$120.50", "$1,200.00"]);
  expect([900, 950].map(price)).toEqual(["$9", "$9.50"]);
});

test("prices become cents without rounding", () => {
  expect(["45", "120.50", "0.5", "1.15", "$1,200.00", " 8.03 "].map(parseMoney)).toEqual([4500, 12050, 50, 115, 120000, 803]);
  expect(["", "a", "1.234", "-5", "1e3", ".", "1,50"].map(parseMoney)).toEqual(Array(7).fill(undefined));
});
