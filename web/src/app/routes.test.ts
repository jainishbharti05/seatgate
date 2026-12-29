import { expect, test } from "vitest";
import { paths } from "../lib/paths";
import { matchRoute } from "./routes";

test("every address that we link to leads to its page", () => {
  expect(matchRoute(paths.home)).toEqual({ page: "home" });
  expect(matchRoute(paths.title("a"))).toEqual({ page: "title", id: "a" });
  expect(matchRoute(paths.event("b"))).toEqual({ page: "event", id: "b" });
  expect(matchRoute(paths.orders)).toMatchObject({ page: "orders" });
  expect(matchRoute(paths.order("c"))).toEqual({ page: "order", id: "c" });
  expect(matchRoute(paths.admin)).toMatchObject({ page: "admin" });
  expect(matchRoute(paths.newEvent)).toMatchObject({ page: "newEvent" });
  expect(matchRoute(paths.adminEvent("d"))).toEqual({ page: "adminEvent", id: "d" });
  expect(matchRoute(paths.gate("e"))).toEqual({ page: "gate", id: "e" });
});

test("a slash at the end changes nothing, and an unknown address is the home page", () => {
  expect(matchRoute("/orders/c/")).toEqual({ page: "order", id: "c" });
  expect(matchRoute("/events/b/nothing")).toEqual({ page: "home" });
});
