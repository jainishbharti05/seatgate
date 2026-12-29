import { expect, test } from "vitest";
import { clearsIn } from "./clearsIn";

test("the time that a line takes is rounded up", () => {
  expect(clearsIn(30, 60)).toContain("within a minute.");
  expect(clearsIn(61, 60)).toContain("within 2 min.");
  expect(clearsIn(5400, 60)).toContain("within 1 h 30 min.");
});

test("no line needs no time, and a stopped one never ends", () => {
  expect(clearsIn(0, 60)).toBe("");
  expect(clearsIn(5, 0)).toBe("The line doesn't move, because nobody is let in.");
});
