import { expect, type Page } from "@playwright/test";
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

/** Buys two seats and returns the buyer's email. */
export async function buyTwoSeats(page: Page, eventId: string): Promise<string> {
  const email = await holdTwoSeats(page, eventId);
  await page.getByRole("button", { name: "Go to payment" }).click();
  await payButton(page).click();
  await expect(booked(page)).toBeVisible(soon);
  return email;
}

/** The tickets of the newest order of whoever is signed in. */
export async function myTickets(page: Page): Promise<{ code: string; qr: string[] }[]> {
  const { bookings } = await (await page.request.get("/api/bookings")).json();
  const { seats } = await (await page.request.get(`/api/bookings/${bookings[0].id}`)).json();
  return seats.map((seat: { ticket: { code: string; qr: string[] } }) => seat.ticket);
}
