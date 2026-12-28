import type { Page } from "@playwright/test";
import { signIn } from "./signIn";

/** Signs in and holds the first two seats of an event. Returns the new account's email. */
export async function holdTwoSeats(page: Page, eventId: string): Promise<string> {
  await page.goto(`/events/${eventId}`);
  await page.getByRole("button", { name: "Seat 1", exact: true }).click();
  await page.getByRole("button", { name: "Seat 2", exact: true }).click();
  const email = await signIn(page);
  await page.getByRole("button", { name: "Hold 2 seats" }).click();
  return email;
}

export const payButton = (page: Page) => page.getByRole("button", { name: "Pay $100.00" });
export const booked = (page: Page) => page.getByRole("heading", { name: "Booked. See you there!" });
// Without a webhook, the worker asks after 15 seconds and then every 30.
export const soon = { timeout: 25_000 };
