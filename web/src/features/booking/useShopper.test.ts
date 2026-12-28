import { expect, test } from "vitest";
import type { Order } from "../../api/types";
import { countBooked } from "./useShopper";

const order = (eventId: string, status: Order["status"], seats: number) =>
  ({ status, event: { id: eventId }, seats: Array(seats).fill({}) }) as Order;

test("only seats of this event that are paid or being paid count", () => {
  const orders = [
    order("here", "confirmed", 2), order("here", "pending_capture", 1), order("here", "canceled", 4),
    order("here", "capture_failed", 5), order("elsewhere", "confirmed", 6),
  ];
  expect(countBooked(orders, "here")).toBe(3);
});
